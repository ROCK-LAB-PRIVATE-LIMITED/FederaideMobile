package com.federaide.terminal

import android.app.KeyguardManager
import android.content.Context
import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyPermanentlyInvalidatedException
import android.security.keystore.KeyProperties
import android.security.keystore.UserNotAuthenticatedException
import android.util.AtomicFile
import android.util.Base64
import expo.modules.kotlin.exception.CodedException
import java.io.File
import java.security.KeyStore
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Stores the FedLite vault secret under Android's secure-screen authentication. */
internal class DeviceKeyring {
    private companion object {
        const val ALIAS = "federaide.device-keyring.v1"
        const val IV_BYTES = 12
        const val AUTH_SECONDS = 30
        const val CIPHER = "AES/GCM/NoPadding"
    }

    private fun file(context: Context) = AtomicFile(File(context.noBackupFilesDir, "device-keyring-v1"))
    private fun store() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }

    fun hasScreenLock(context: Context): Boolean =
        context.getSystemService(KeyguardManager::class.java)?.isDeviceSecure == true

    fun hasSecret(context: Context): Boolean = hasWrappedSecret(file(context))

    private fun hasWrappedSecret(target: AtomicFile): Boolean =
        target.baseFile.exists() || File(target.baseFile.path + ".bak").exists()

    @Synchronized
    fun readOrCreate(context: Context, fresh: Boolean): String? = checked {
        val target = file(context)
        if (hasWrappedSecret(target)) return@checked read(target)
        if (!fresh) return@checked null

        // Twenty URL-safe characters from 120 bits of independent randomness.
        val entropy = ByteArray(15).also(SecureRandom()::nextBytes)
        try {
            val secret = Base64.encodeToString(entropy, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)
            wrap(target, secret)
            secret
        } finally {
            entropy.fill(0)
        }
    }

    @Synchronized
    fun migrate(context: Context, secret: String) = checked {
        val target = file(context)
        if (!hasWrappedSecret(target)) wrap(target, secret)
    }

    private fun read(target: AtomicFile): String {
        val key = store().getKey(ALIAS, null) as? SecretKey ?: throw KeyPermanentlyInvalidatedException()
        val encrypted = target.readFully()
        check(encrypted.size >= IV_BYTES + 16)
        val cipher = Cipher.getInstance(CIPHER)
        cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, encrypted, 0, IV_BYTES))
        val secret = cipher.doFinal(encrypted, IV_BYTES, encrypted.size - IV_BYTES)
        return try {
            secret.toString(Charsets.UTF_8)
        } finally {
            secret.fill(0)
        }
    }

    @Suppress("DEPRECATION")
    private fun wrap(target: AtomicFile, secret: String) {
        val keys = store()
        val key = keys.getKey(ALIAS, null) as? SecretKey ?: KeyGenerator
            .getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").run {
                val spec = KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setKeySize(256)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .setUserAuthenticationRequired(true)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                    spec.setUserAuthenticationParameters(
                        AUTH_SECONDS, KeyProperties.AUTH_DEVICE_CREDENTIAL or KeyProperties.AUTH_BIOMETRIC_STRONG
                    )
                } else {
                    spec.setUserAuthenticationValidityDurationSeconds(AUTH_SECONDS)
                }
                init(spec.build())
                generateKey()
            }
        val cipher = Cipher.getInstance(CIPHER)
        cipher.init(Cipher.ENCRYPT_MODE, key)
        check(cipher.iv.size == IV_BYTES)
        val plaintext = secret.toByteArray(Charsets.UTF_8)
        val encrypted = try {
            cipher.doFinal(plaintext)
        } finally {
            plaintext.fill(0)
        }
        val stream = target.startWrite()
        try {
            stream.write(cipher.iv)
            stream.write(encrypted)
            target.finishWrite(stream)
        } catch (error: Exception) {
            target.failWrite(stream)
            throw error
        }
    }

    private inline fun <T> checked(action: () -> T): T = try {
        action()
    } catch (_: UserNotAuthenticatedException) {
        throw CodedException("DEVICE_KEYRING_REAUTH", "Android authentication is required.", null)
    } catch (_: KeyPermanentlyInvalidatedException) {
        throw CodedException("DEVICE_KEYRING_INVALIDATED", "Android invalidated the device key.", null)
    }
}
