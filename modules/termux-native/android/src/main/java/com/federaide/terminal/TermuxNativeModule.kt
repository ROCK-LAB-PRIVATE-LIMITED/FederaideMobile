/*
 * FEDERaiDE Mobile is an android app that runs the federaide harness with appropriate UI.
 * Copyright (C) 2026-2027  ROCK LAB PRIVATE LIMITED
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published
 * by the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program.  If not, see <https://www.gnu.org/licenses/>.
 */

package com.federaide.terminal

import android.app.Activity
import android.app.KeyguardManager
import android.provider.Settings
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.pdf.PdfRenderer
import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.system.ErrnoException
import android.system.Os
import android.system.OsConstants
import android.view.WindowInsets
import android.util.Base64
import android.util.Log
import androidx.core.content.FileProvider
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import expo.modules.kotlin.functions.Queues
import expo.modules.kotlin.Promise
import org.json.JSONObject
import java.io.*
import java.nio.charset.StandardCharsets
import java.util.UUID
import java.util.concurrent.Executors
import java.util.concurrent.TimeoutException
import kotlin.concurrent.thread

class TermuxNativeModule : Module() {
    private val bridgeExecutor = Executors.newSingleThreadExecutor()
    private val pdfExecutor = Executors.newSingleThreadExecutor()
    private var bridgeProcess: Process? = null
    private var bridgeInput: BufferedWriter? = null
    private val voiceAudio = VoiceAudio()
    private val deviceKeyring = DeviceKeyring()
    private var credentialConfirmation: Promise? = null
    private val credentialRequest = 41803
    private var wavPicker: Promise? = null
    private val wavPickerRequest = 41802

    private val context: Context
        get() = appContext.reactContext ?: throw IllegalStateException("React context is null")

    override fun definition() = ModuleDefinition {
        Name("TermuxNative")

        Events("onTermuxLog", "onLiteMessage", "onLiteExit")

        AsyncFunction("hasDeviceScreenLock") { deviceKeyring.hasScreenLock(context) }
        AsyncFunction("hasDeviceKeyringSecret") { deviceKeyring.hasSecret(context) }
        AsyncFunction("readDeviceKeyringSecret") { fresh: Boolean -> deviceKeyring.readOrCreate(context, fresh) }
        AsyncFunction("storeDeviceKeyringSecret") { secret: String -> deviceKeyring.migrate(context, secret) }
        AsyncFunction("openDeviceSecuritySettings") {
            requireNotNull(appContext.currentActivity).startActivity(Intent(Settings.ACTION_SECURITY_SETTINGS))
        }.runOnQueue(Queues.MAIN)

        @Suppress("DEPRECATION")
        AsyncFunction("confirmDeviceCredential") { title: String, promise: Promise ->
            val activity = appContext.currentActivity
            val keyguard = context.getSystemService(KeyguardManager::class.java)
            val intent = keyguard?.createConfirmDeviceCredentialIntent(title, null)
            if (activity == null || intent == null || credentialConfirmation != null) {
                promise.resolve(false)
            } else {
                credentialConfirmation = promise
                try {
                    activity.startActivityForResult(intent, credentialRequest)
                } catch (_: Exception) {
                    credentialConfirmation = null
                    promise.resolve(false)
                }
            }
        }.runOnQueue(Queues.MAIN)

        AsyncFunction("startVoiceRecording") { voiceAudio.record(context.cacheDir) }
        AsyncFunction("stopVoiceRecording") { voiceAudio.finishRecording() }
        AsyncFunction("discardVoiceRecording") { voiceAudio.discardRecording() }
        AsyncFunction("deleteVoiceAudio") { path: String -> voiceAudio.delete(context.cacheDir, path) }
        AsyncFunction("playVoiceAudio") { path: String -> voiceAudio.play(context.cacheDir, path) }.runOnQueue(Queues.MAIN)
        AsyncFunction("stopVoiceAudio") { voiceAudio.stopPlayback() }.runOnQueue(Queues.MAIN)

        AsyncFunction("pickVoiceWav") { promise: Promise ->
            if (wavPicker != null) {
                promise.reject("VOICE_PICKER_BUSY", null, null)
            } else {
                try {
                    val picker = Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                        addCategory(Intent.CATEGORY_OPENABLE)
                        type = "*/*"
                        putExtra(Intent.EXTRA_MIME_TYPES, arrayOf("audio/wav", "audio/x-wav", "audio/vnd.wave", "application/octet-stream"))
                    }
                    wavPicker = promise
                    requireNotNull(appContext.currentActivity).startActivityForResult(picker, wavPickerRequest)
                } catch (error: Exception) {
                    wavPicker = null
                    promise.reject("VOICE_PICKER_FAILED", null, error)
                }
            }
        }.runOnQueue(Queues.MAIN)

        OnActivityResult { activity, (requestCode, resultCode, data) ->
            if (requestCode == credentialRequest) {
                val promise = credentialConfirmation
                credentialConfirmation = null
                promise?.resolve(resultCode == Activity.RESULT_OK)
            }
            if (requestCode == wavPickerRequest) {
                val promise = wavPicker
                wavPicker = null
                val uri = data?.data
                if (promise != null) {
                    if (resultCode != Activity.RESULT_OK || uri == null) {
                        promise.resolve(null)
                    } else {
                        thread(name = "FederaideVoiceImport") {
                            try {
                                promise.resolve(voiceAudio.importWav(activity.applicationContext, uri))
                            } catch (error: Exception) {
                                promise.reject("VOICE_WAV_INVALID", null, error)
                            }
                        }
                    }
                }
            }
        }

        AsyncFunction("shareIDEExport") { path: String, mimeType: String, title: String ->
            val directory = File(context.cacheDir, "fedlite-shares").canonicalFile
            val export = File(path).canonicalFile
            require(export.parentFile?.parentFile == directory && export.isFile)
            val uri = FileProvider.getUriForFile(context, "${context.packageName}.ide-share", export)
            val share = Intent(Intent.ACTION_SEND).apply {
                type = mimeType
                putExtra(Intent.EXTRA_STREAM, uri)
                clipData = ClipData.newRawUri(export.name, uri)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            }
            requireNotNull(appContext.currentActivity).startActivity(Intent.createChooser(share, title))
        }.runOnQueue(Queues.MAIN)

        AsyncFunction("showSessionBanner") { channel: String, body: String ->
            val intent = Intent(context, AgentSessionService::class.java)
                .putExtra("channel", channel).putExtra("body", body)
            if (Build.VERSION.SDK_INT >= 26) context.startForegroundService(intent) else context.startService(intent)
            true
        }
        AsyncFunction("hideSessionBanner") {
            context.stopService(Intent(context, AgentSessionService::class.java))
        }

        AsyncFunction("uiHaptic") { hold: Boolean ->
            val view = appContext.currentActivity?.window?.decorView
            val effect = if (hold) android.view.HapticFeedbackConstants.LONG_PRESS
                else android.view.HapticFeedbackConstants.KEYBOARD_TAP
            if (view?.performHapticFeedback(effect) != true &&
                android.provider.Settings.System.getInt(context.contentResolver,
                    android.provider.Settings.System.HAPTIC_FEEDBACK_ENABLED, 1) == 1) {
                val vibrator = if (Build.VERSION.SDK_INT >= 31) {
                    context.getSystemService(android.os.VibratorManager::class.java)?.defaultVibrator
                } else context.getSystemService(android.os.Vibrator::class.java)
                val duration = if (hold) 55L else 22L
                if (vibrator != null && Build.VERSION.SDK_INT >= 26) {
                    val pulse = android.os.VibrationEffect.createOneShot(duration,
                        android.os.VibrationEffect.DEFAULT_AMPLITUDE)
                    if (Build.VERSION.SDK_INT >= 33) {
                        vibrator.vibrate(pulse, android.os.VibrationAttributes.createForUsage(
                            android.os.VibrationAttributes.USAGE_TOUCH))
                    } else vibrator.vibrate(pulse)
                } else vibrator?.vibrate(duration)
            }
            Unit
        }.runOnQueue(Queues.MAIN)

        AsyncFunction("copyIDEText") { text: String, label: String ->
            val clipboard = requireNotNull(context.getSystemService(ClipboardManager::class.java))
            clipboard.setPrimaryClip(ClipData.newPlainText(label, text))
        }.runOnQueue(Queues.MAIN)

        AsyncFunction("readIDEClipboard") {
            val clipboard = requireNotNull(context.getSystemService(ClipboardManager::class.java))
            val clip = clipboard.primaryClip
            if (clip != null && clip.itemCount > 0) clip.getItemAt(0).text?.toString().orEmpty() else ""
        }.runOnQueue(Queues.MAIN)

        AsyncFunction("renderFedlitePDFPage") { path: String, index: Int, promise: Promise ->
            pdfExecutor.execute {
                try {
                    promise.resolve(renderFedlitePDFPage(path, index))
                } catch (error: TimeoutException) {
                    promise.reject("PDF_RENDER_TIMEOUT", null, error)
                } catch (error: Exception) {
                    promise.reject("PDF_RENDER_FAILED", error.message, error)
                }
            }
        }

        AsyncFunction("renderChatPDFPage") { path: String, index: Int ->
            ParcelFileDescriptor.open(File(path), ParcelFileDescriptor.MODE_READ_ONLY).use { descriptor ->
                PdfRenderer(descriptor).use { renderer ->
                    renderer.openPage(index).use { page ->
                        val scale = minOf(1200.0 / page.width, 1600.0 / page.height)
                        val width = (page.width * scale).toInt().coerceAtLeast(1)
                        val height = (page.height * scale).toInt().coerceAtLeast(1)
                        val bitmap = Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888)
                        try {
                            bitmap.eraseColor(Color.WHITE)
                            page.render(bitmap, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                            val encoded = ByteArrayOutputStream().use { output ->
                                if (!bitmap.compress(Bitmap.CompressFormat.JPEG, 90, output)) {
                                    throw IOException("Could not encode PDF page")
                                }
                                Base64.encodeToString(output.toByteArray(), Base64.NO_WRAP)
                            }
                            JSONObject().put("total", renderer.pageCount)
                                .put("data", "data:image/jpeg;base64,$encoded")
                                .put("width", width)
                                .put("height", height)
                                .toString()
                        } finally {
                            bitmap.recycle()
                        }
                    }
                }
            }
        }

        AsyncFunction("getNavigationBarInset") {
            val insets = appContext.currentActivity?.window?.decorView?.rootWindowInsets
            val bottom = when {
                insets == null -> 0
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.R ->
                    insets.getInsetsIgnoringVisibility(WindowInsets.Type.navigationBars()).bottom
                else -> insets.stableInsetBottom
            }
            bottom / context.resources.displayMetrics.density.toDouble()
        }

        AsyncFunction("getLastCrashLog") { promise: Promise ->
            try {
                val crashFile = File(context.filesDir, "last_crash.txt")
                if (crashFile.exists()) {
                    promise.resolve(crashFile.readText())
                } else {
                    promise.resolve(null)
                }
            } catch (e: Exception) {
                promise.resolve(null)
            }
        }

        AsyncFunction("setupEnvironment") { promise: Promise ->
            Thread {
                try {
                    val filesDir = context.filesDir
                    val usrDir = File(filesDir, "usr")
                    val homeDir = File(filesDir, "home")
                    homeDir.mkdirs()

                    if (!TermuxInstaller.isInstalled(context)) {
                        emitLog("mobile_lite_native_initializing")
                        TermuxInstaller.installEnvironment(context, object : TermuxInstaller.LogCallback {
                            override fun onLog(key: String, values: Map<String, Any>) {
                                emitLog(key, values)
                            }
                        })
                    } else {
                        emitLog("mobile_lite_native_verified")
                        
                        // Copy real GPG keys from share/termux-keyring into etc/apt/trusted.gpg.d safely
                        try {
                            val gpgShareDir = File(usrDir, "share/termux-keyring")
                            val gpgAptDir = File(usrDir, "etc/apt/trusted.gpg.d")
                            gpgAptDir.mkdirs()
                            if (gpgShareDir.exists()) {
                                gpgShareDir.listFiles()?.forEach { keyFile ->
                                    if (keyFile.isFile && keyFile.name.endsWith(".gpg")) {
                                        val destKey = File(gpgAptDir, keyFile.name)
                                        try { destKey.delete() } catch (ignored: Exception) {}
                                        try { keyFile.copyTo(destKey, overwrite = true) } catch (ignored: Exception) {}
                                    }
                                }
                            }
                        } catch (ignored: Exception) {}

                        TermuxInstaller.fixPermissionsRecursive(filesDir)
                    }

                    installPackageCommand(filesDir)
                    promise.resolve(true)
                } catch (e: Exception) {
                    emitLog("mobile_lite_native_failed", mapOf("detail" to e.message.orEmpty()), "error")
                    promise.reject("SETUP_ERROR", e.message, e)
                }
            }.start()
        }

        AsyncFunction("executeCommand") { command: String, args: List<String>?, stdin: String?, promise: Promise ->
            Thread {
                try {
                    val filesDir = context.filesDir
                    val usrDir = File(filesDir, "usr")
                    val homeDir = File(filesDir, "home")
                    val bashBin = File(usrDir, "bin/bash")
                    val linkerBin = File("/system/bin/linker64")

                    val commandLine = if (command == "bash" && args != null && args.isNotEmpty() && args[0] == "-c") {
                        args.subList(1, args.size).joinToString(" ")
                    } else if (args != null && args.isNotEmpty()) {
                        "$command " + args.joinToString(" ")
                    } else {
                        command
                    }

                    // Direct invocation via system linker64 (Termux Google Play implementation)
                    val cmdList = mutableListOf(
                        linkerBin.absolutePath,
                        bashBin.absolutePath,
                        "-c",
                        commandLine
                    )

                    emitLog("mobile_lite_native_exec", mapOf("command" to commandLine))

                    val pb = ProcessBuilder(cmdList)
                    pb.directory(homeDir)
                    pb.environment().putAll(buildEnvironment(usrDir, homeDir))
                    pb.redirectErrorStream(true)

                    val process = pb.start()

                    if (!stdin.isNullOrEmpty()) {
                        try {
                            val writer = BufferedWriter(OutputStreamWriter(process.outputStream, StandardCharsets.UTF_8))
                            writer.write(stdin)
                            writer.flush()
                            writer.close()
                        } catch (ignored: Exception) {}
                    }

                    val stdoutStream = ByteArrayOutputStream()
                    val reader = BufferedReader(InputStreamReader(process.inputStream, StandardCharsets.UTF_8))
                    var line: String?
                    val logFile = File(filesDir, "install_debug.log")
                    val logWriter = FileWriter(logFile, true)

                    while (reader.readLine().also { line = it } != null) {
                        Log.i("TermuxLog", line!!)
                        logWriter.write(line + "\n")
                        logWriter.flush()
                        this@TermuxNativeModule.sendEvent("onTermuxLog", mapOf("message" to line!!))
                        stdoutStream.write((line + "\n").toByteArray(StandardCharsets.UTF_8))
                    }
                    logWriter.close()

                    val exitCode = process.waitFor()
                    val output = String(stdoutStream.toByteArray(), StandardCharsets.UTF_8)

                    promise.resolve(mapOf(
                        "exitCode" to exitCode,
                        "output" to output
                    ))
                } catch (e: Exception) {
                    emitLog("mobile_lite_native_exec_failed", mapOf("detail" to e.message.orEmpty()), "error")
                    promise.reject("EXEC_FAILED", e.message, e)
                }
            }.start()
        }

        AsyncFunction("startLiteBridge") { promise: Promise ->
            bridgeExecutor.execute {
                try {
                    if (bridgeProcess?.isAlive == true) {
                        Log.i("TermuxNative", "Reusing running Fedlite bridge")
                        promise.resolve(true)
                        return@execute
                    }
                    val usrDir = File(context.filesDir, "usr")
                    val homeDir = File(context.filesDir, "home")
                    registerAndroidFonts(homeDir)
                    val keystore = File(homeDir, ".fedlite/keystore.enc.json")
                    if (keystore.isFile) android.system.Os.chmod(keystore.absolutePath, 384) // 0600
                    val nativeLibs = File(context.applicationInfo.nativeLibraryDir)
                    val binary = File(nativeLibs, "libfedlite_mobile.so")
                    val gitLauncher = File(nativeLibs, "libfedlite_git.so")
                    val env = buildEnvironment(usrDir, homeDir).toMutableMap()
                    if (gitLauncher.isFile) {
                        try {
                            val bin = File(context.filesDir, "fedlite-launchers")
                            bin.mkdirs()
                            val git = File(bin, "git")
                            val target = try { Os.readlink(git.absolutePath) } catch (_: ErrnoException) { null }
                            if (target != gitLauncher.absolutePath) {
                                val staged = File(bin, "git-" + UUID.randomUUID())
                                try {
                                    Os.symlink(gitLauncher.absolutePath, staged.absolutePath)
                                    Os.rename(staged.absolutePath, git.absolutePath)
                                } finally {
                                    staged.delete()
                                }
                            }
                            env["PATH"] = bin.absolutePath + ":" + env.getValue("PATH")
                        } catch (error: ErrnoException) {
                            Log.w("TermuxNative", "Could not prepare the Fedlite Git launcher", error)
                        }
                    }
                    val process = ProcessBuilder(binary.absolutePath)
                        .directory(homeDir)
                        .apply { environment().putAll(env) }
                        .start()
                    bridgeProcess = process
                    bridgeInput = process.outputStream.bufferedWriter(StandardCharsets.UTF_8)
                    Log.i("TermuxNative", "Started Fedlite bridge")

                    Thread {
                        try {
                            process.errorStream.bufferedReader(StandardCharsets.UTF_8).useLines { lines ->
                                lines.forEach { sendEvent("onTermuxLog", mapOf("message" to it, "level" to "error")) }
                            }
                        } catch (_: IOException) {}
                    }.start()

                    Thread {
                        try {
                            process.inputStream.bufferedReader(StandardCharsets.UTF_8).useLines { lines ->
                                lines.forEach { sendEvent("onLiteMessage", mapOf("raw" to it)) }
                            }
                        } catch (_: IOException) {
                        } finally {
                            val code = process.waitFor()
                            sendEvent("onLiteExit", mapOf("code" to code))
                        }
                    }.start()
                    promise.resolve(true)
                } catch (e: Exception) {
                    promise.reject("BRIDGE_START_ERROR", e.message, e)
                }
            }
        }

        AsyncFunction("sendToLite") { message: String, promise: Promise ->
            bridgeExecutor.execute {
                try {
                    val input = bridgeInput ?: throw IOException("Bridge unavailable")
                    input.write(message)
                    input.newLine()
                    input.flush()
                    promise.resolve(true)
                } catch (e: IOException) {
                    promise.reject("BRIDGE_WRITE_ERROR", e.message, e)
                }
            }
        }

        OnDestroy {
            wavPicker?.resolve(null)
            wavPicker = null
            voiceAudio.close()
            appContext.reactContext?.let { it.stopService(Intent(it, AgentSessionService::class.java)) }
            pdfExecutor.shutdownNow()
            bridgeExecutor.execute {
                try { bridgeInput?.close() } catch (_: IOException) {}
                bridgeProcess?.destroy()
                bridgeInput = null
                bridgeProcess = null
            }
            bridgeExecutor.shutdown()
        }
    }

    private fun registerAndroidFonts(homeDir: File) {
        // Fedlite already searches this font cache before requesting missing fonts.
        val catalog = File(homeDir, ".fedlite/fonts/android-system")
        val extensions = setOf("ttf", "otf", "ttc", "otc")
        for (partition in listOf("system", "product", "system_ext")) {
            val source = File("/$partition/fonts")
            val fonts = source.listFiles() ?: continue
            val destination = File(catalog, partition)
            if (!destination.mkdirs() && !destination.isDirectory) continue
            for (font in fonts) {
                if (font.extension.lowercase() !in extensions || !font.isFile || !font.canRead()) continue
                try {
                    Os.symlink(font.absolutePath, File(destination, font.name).absolutePath)
                } catch (error: ErrnoException) {
                    if (error.errno != OsConstants.EEXIST) {
                        Log.d("FedliteFonts", font.name, error)
                    }
                }
            }
        }
    }

    private fun renderFedlitePDFPage(path: String, index: Int): String {
        val page = (index.toLong() + 1).toString()
        val directory = File(context.cacheDir, "fedlite-pdf-" + UUID.randomUUID())
        if (!directory.mkdir()) throw IOException(directory.path)
        try {
            val home = File(context.filesDir, "home")
            val usr = File(context.filesDir, "usr")
            val binary = File(context.applicationInfo.nativeLibraryDir, "libfedlite_mobile.so")
            val log = File(directory, "worker.log")
            val process = ProcessBuilder(
                binary.absolutePath, "--render-pdf", path, directory.absolutePath,
                "200", "12000000", page, page, "1", "1", directory.absolutePath
            ).directory(home)
                .apply { environment().putAll(buildEnvironment(usr, home)) }
                .redirectErrorStream(true)
                .start()
            val capture = thread(isDaemon = true) {
                try {
                    process.inputStream.use { input -> log.outputStream().use { input.copyTo(it) } }
                } catch (_: IOException) {}
            }
            try {
                val status = waitForPDFWorker(process)
                capture.join(1000)
                if (status != 0) throw IOException(log.readText().trim().takeLast(1600))
            } finally {
                process.destroy()
            }
            val output = File(directory, "page-" + page.padStart(4, '0') + ".png")
            val dimensions = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(output.absolutePath, dimensions)
            var width = dimensions.outWidth
            var height = dimensions.outHeight
            var mime = "image/png"
            val bytes = if (output.length() <= 768 * 1024) output.readBytes() else {
                val options = BitmapFactory.Options().apply {
                    inSampleSize = if (maxOf(width, height) > 3000) 2 else 1
                }
                val bitmap = BitmapFactory.decodeFile(output.absolutePath, options) ?: throw IOException(output.name)
                try {
                    width = bitmap.width
                    height = bitmap.height
                    mime = "image/jpeg"
                    ByteArrayOutputStream().use { stream ->
                        if (!bitmap.compress(Bitmap.CompressFormat.JPEG, 94, stream)) throw IOException(output.name)
                        stream.toByteArray()
                    }
                } finally {
                    bitmap.recycle()
                }
            }
            val data = Base64.encodeToString(bytes, Base64.NO_WRAP)
            return JSONObject().put("total", File(directory, "count.txt").readText().trim().toInt())
                .put("data", "data:$mime;base64,$data")
                .put("width", width)
                .put("height", height)
                .put("missingFonts", File(directory, output.name + ".font-retry").isFile)
                .toString()
        } finally {
            directory.deleteRecursively()
        }
    }

    private fun waitForPDFWorker(process: Process): Int {
        val deadline = SystemClock.elapsedRealtime() + 45_000
        while (SystemClock.elapsedRealtime() < deadline) {
            try {
                return process.exitValue()
            } catch (_: IllegalThreadStateException) {
                Thread.sleep(50)
            }
        }
        throw TimeoutException()
    }

    private fun emitLog(key: String, values: Map<String, Any> = emptyMap(), level: String = "info") {
        sendEvent("onTermuxLog", mapOf("key" to key, "values" to values, "level" to level))
    }

    private fun installPackageCommand(filesDir: File) {
        val bin = File(filesDir, "federaide-bin")
        bin.mkdirs()
        val temporary = File.createTempFile("fpkg-", ".tmp", bin)
        try {
            context.assets.open("fpkg").use { input -> temporary.outputStream().use { input.copyTo(it) } }
            Os.chmod(temporary.absolutePath, 448) // 0700
            Os.rename(temporary.absolutePath, File(bin, "fpkg").absolutePath)
        } finally {
            temporary.delete()
        }
    }

    private fun buildEnvironment(usrDir: File, homeDir: File): Map<String, String> {
        val usrLib = File(usrDir, "lib").absolutePath
        val usrBin = File(usrDir, "bin").absolutePath
        val homeLocalBin = File(homeDir, ".local/bin").absolutePath
        val appBin = File(context.filesDir, "federaide-bin").absolutePath
        val nativeLibDir = context.applicationInfo.nativeLibraryDir
        val termuxExec = File(nativeLibDir, "libtermux-exec.so")
        val cacheDir = context.cacheDir.absolutePath

        // Ensure all APT and DPKG runtime database directories exist
        File(context.cacheDir, "apt/archives/partial").mkdirs()
        File(usrDir, "var/cache/apt/archives/partial").mkdirs()
        File(usrDir, "var/lib/dpkg/info").mkdirs()
        File(usrDir, "var/lib/dpkg/updates").mkdirs()
        File(usrDir, "var/lib/dpkg/triggers").mkdirs()
        File(usrDir, "var/log/apt").mkdirs()
        File(usrDir, "etc/apt/apt.conf.d").mkdirs()
        File(usrDir, "etc/apt/preferences.d").mkdirs()

        val statusFile = File(usrDir, "var/lib/dpkg/status")
        if (!statusFile.exists()) {
            try { statusFile.createNewFile() } catch (ignored: Exception) {}
        }
        val availableFile = File(usrDir, "var/lib/dpkg/available")
        if (!availableFile.exists()) {
            try { availableFile.createNewFile() } catch (ignored: Exception) {}
        }

        val env = mutableMapOf(
            "HOME" to homeDir.absolutePath,
            "PREFIX" to usrDir.absolutePath,
            "TERMUX_PREFIX" to usrDir.absolutePath,
            "TERMUX__PREFIX" to usrDir.absolutePath,
            "TERMUX__HOME" to homeDir.absolutePath,
            "SHELL" to "$usrBin/bash",
            "TERMINFO" to File(usrDir, "share/terminfo").absolutePath,
            "CACHE_DIR" to cacheDir,
            "PATH" to "$homeLocalBin:$appBin:$usrBin:/system/bin",
            // Termux packages must resolve their own C++ runtime before APK libraries.
            "LD_LIBRARY_PATH" to "$usrLib:$nativeLibDir",
            "TMPDIR" to File(usrDir, "tmp").absolutePath,
            "TERM" to "xterm-256color",
            "LANG" to "en_US.UTF-8",
            "PYTHONUNBUFFERED" to "1",
            "ANDROID_DATA" to "/data",
            "ANDROID_ROOT" to "/system"
        )

        // Inject our native execve interceptor into every child process
        if (termuxExec.exists()) {
            env["LD_PRELOAD"] = termuxExec.absolutePath
        }

        return env
    }

}
