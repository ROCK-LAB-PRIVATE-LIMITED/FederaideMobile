package com.federaide.terminal

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaPlayer
import android.media.MediaRecorder
import android.net.Uri
import android.os.Handler
import android.os.Looper
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.ArrayDeque
import kotlin.concurrent.thread

internal class VoiceAudio {
    private class Recording(val file: File, val source: AudioRecord) {
        lateinit var worker: Thread
        @Volatile var stopping = false
        @Volatile var succeeded = false
    }

    @Volatile private var recording: Recording? = null
    private var player: MediaPlayer? = null
    private var current: File? = null
    private val queue = ArrayDeque<File>()
    private val main = Handler(Looper.getMainLooper())
    private val rate = 16_000
    private val maxBytes = rate * 2 * 60

    @Suppress("MissingPermission")
    @Synchronized
    fun record(cache: File) {
        check(recording == null)
        val bufferSize = AudioRecord.getMinBufferSize(rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        check(bufferSize > 0)
        val file = File.createTempFile("fedlite-voice-record-", ".wav", cache)
        try {
            val source = AudioRecord(MediaRecorder.AudioSource.MIC, rate, AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT, bufferSize * 2)
            try {
                source.startRecording()
                check(source.recordingState == AudioRecord.RECORDSTATE_RECORDING)
                val started = Recording(file, source)
                started.worker = thread(name = "FederaideVoiceRecording") {
                    try {
                        RandomAccessFile(file, "rw").use { output ->
                            val buffer = ByteArray(bufferSize)
                            output.seek(44)
                            var size = 0
                            while (!started.stopping && size < maxBytes) {
                                val count = source.read(buffer, 0, minOf(buffer.size, maxBytes - size))
                                if (count <= 0) break
                                output.write(buffer, 0, count)
                                size += count
                            }
                            output.seek(0)
                            output.write(waveHeader(size))
                            started.succeeded = size > 0
                        }
                    } catch (_: Exception) {
                        started.succeeded = false
                    } finally {
                        runCatching { source.stop() }
                        source.release()
                    }
                }
                recording = started
            } catch (error: Exception) {
                source.release()
                throw error
            }
        } catch (error: Exception) {
            file.delete()
            throw error
        }
    }

    private fun waveHeader(size: Int): ByteArray = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN)
        .put("RIFF".toByteArray()).putInt(36 + size).put("WAVEfmt ".toByteArray())
        .putInt(16).putShort(1).putShort(1).putInt(rate).putInt(rate * 2).putShort(2).putShort(16)
        .put("data".toByteArray()).putInt(size).array()

    @Synchronized
    fun finishRecording(): String {
        val started = checkNotNull(recording)
        recording = null
        started.stopping = true
        runCatching { started.source.stop() }
        started.worker.join(1500)
        if (!started.succeeded) {
            started.file.delete()
            error("Recording unavailable")
        }
        return started.file.absolutePath
    }

    fun discardRecording() {
        runCatching { finishRecording() }.getOrNull()?.let { File(it).delete() }
    }

    fun importWav(context: Context, uri: Uri): String {
        val limit = 2 * 1024 * 1024
        val audio = requireNotNull(context.contentResolver.openInputStream(uri)).use { input ->
            val output = ByteArrayOutputStream()
            val buffer = ByteArray(8192)
            while (true) {
                val count = input.read(buffer)
                if (count < 0) break
                require(output.size() + count <= limit)
                output.write(buffer, 0, count)
            }
            output.toByteArray()
        }
        require(audio.size >= 44)
        require(String(audio, 0, 4, Charsets.US_ASCII) == "RIFF" &&
            String(audio, 8, 4, Charsets.US_ASCII) == "WAVE")
        val file = File.createTempFile("fedlite-voice-import-", ".wav", context.cacheDir)
        try {
            file.writeBytes(audio)
            return file.absolutePath
        } catch (error: Exception) {
            file.delete()
            throw error
        }
    }

    private fun cacheFile(cache: File, path: String, prefix: String): File? {
        val file = File(path)
        if (!file.name.startsWith(prefix) || file.canonicalFile != File(cache.canonicalFile, file.name)) return null
        return file
    }

    fun delete(cache: File, path: String) {
        cacheFile(cache, path, "fedlite-voice-")?.let(::deleteTemporaryAudio)
    }

    fun play(cache: File, path: String) {
        val file = requireNotNull(cacheFile(cache, path, "fedlite-voice-play-")
            ?: cacheFile(cache, path, "fedlite-voice-cached-")?.takeIf { it.extension in setOf("wav", "mp3") })
        if (queue.size >= 224) {
            deleteTemporaryAudio(file)
            return
        }
        queue.add(file)
        playNext()
    }

    private fun playNext() {
        if (player != null || queue.isEmpty()) return
        val file = queue.removeFirst()
        val audio = MediaPlayer()
        current = file
        player = audio
        fun completed() {
            if (player !== audio) return
            releasePlayer()
            playNext()
        }
        try {
            audio.setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
            audio.setDataSource(file.absolutePath)
            audio.setOnPreparedListener { if (player === audio) audio.start() }
            audio.setOnCompletionListener { completed() }
            audio.setOnErrorListener { _, _, _ -> completed(); true }
            audio.prepareAsync()
        } catch (_: Exception) {
            completed()
        }
    }

    private fun releasePlayer() {
        player?.release()
        player = null
        current?.let(::deleteTemporaryAudio)
        current = null
    }

    fun stopPlayback() {
        releasePlayer()
        while (queue.isNotEmpty()) deleteTemporaryAudio(queue.removeFirst())
    }

    private fun deleteTemporaryAudio(file: File) {
        if (!file.name.startsWith("fedlite-voice-cached-")) file.delete()
    }

    fun close() {
        main.post { stopPlayback() }
        if (recording != null) thread { discardRecording() }
    }
}
