package com.federaide.terminal

import android.app.Activity
import android.app.KeyguardManager
import android.hardware.biometrics.BiometricManager.Authenticators
import android.hardware.biometrics.BiometricPrompt as PlatformPrompt
import android.os.Build
import android.os.CancellationSignal
import android.os.Handler
import android.os.Looper
import androidx.biometric.BiometricPrompt
import androidx.fragment.app.FragmentActivity
import expo.modules.kotlin.Promise

/** Coordinates Full Auto and keyring prompts on Android's main thread. */
internal class DeviceAuthentication {
    private val main = Handler(Looper.getMainLooper())
    private val executor = java.util.concurrent.Executor { main.post(it) }
    private var nextRequestCode = 42000
    private var active: Attempt? = null

    private class Attempt(
        val activity: Activity,
        val title: String,
        val credentialLabel: String,
        val promise: Promise,
        var pinOnly: Boolean,
    ) {
        var phase = 0
        var requestCode: Int? = null
        var cancelPrompt: (() -> Unit)? = null
        var timeout: Runnable? = null
    }

    fun authenticate(activity: Activity?, title: String, credentialLabel: String, pinOnly: Boolean, promise: Promise) {
        if (active != null) {
            promise.resolve("busy")
            return
        }
        if (activity == null || activity.isFinishing || activity.isDestroyed) {
            promise.resolve("interrupted")
            return
        }
        val keyguard = activity.getSystemService(KeyguardManager::class.java)
        if (keyguard?.isDeviceSecure != true) {
            promise.resolve("unavailable")
            return
        }
        val attempt = Attempt(activity, title, credentialLabel, promise, pinOnly)
        active = attempt
        attempt.timeout = Runnable { finish(attempt, "timed_out", dismiss = true) }.also {
            main.postDelayed(it, 45000)
        }
        show(attempt)
    }

    @Suppress("DEPRECATION")
    private fun show(attempt: Attempt) {
        val activity = attempt.activity
        val phase = ++attempt.phase
        try {
            when {
                attempt.pinOnly -> showScreenLock(attempt)
                Build.VERSION.SDK_INT >= Build.VERSION_CODES.R -> {
                    val allowed = Authenticators.BIOMETRIC_STRONG or Authenticators.DEVICE_CREDENTIAL
                    val cancel = CancellationSignal()
                    attempt.cancelPrompt = cancel::cancel
                    PlatformPrompt.Builder(activity).setTitle(attempt.title)
                        .setAllowedAuthenticators(allowed).build()
                        .authenticate(cancel, executor, object : PlatformPrompt.AuthenticationCallback() {
                            override fun onAuthenticationSucceeded(result: PlatformPrompt.AuthenticationResult) {
                                if (attempt.phase == phase) finish(attempt, "success")
                            }
                            override fun onAuthenticationError(code: Int, message: CharSequence) {
                                onError(attempt, phase, code)
                            }
                        })
                }
                activity is FragmentActivity && !activity.supportFragmentManager.isStateSaved -> {
                    val prompt = BiometricPrompt(activity, executor, object : BiometricPrompt.AuthenticationCallback() {
                        override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                            if (attempt.phase == phase) finish(attempt, "success")
                        }
                        override fun onAuthenticationError(code: Int, message: CharSequence) {
                            onError(attempt, phase, code)
                        }
                    })
                    attempt.cancelPrompt = prompt::cancelAuthentication
                    prompt.authenticate(BiometricPrompt.PromptInfo.Builder().setTitle(attempt.title)
                        .setNegativeButtonText(attempt.credentialLabel)
                        .setAllowedAuthenticators(androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_STRONG).build())
                }
                else -> showScreenLock(attempt)
            }
        } catch (_: Exception) {
            finish(attempt, "interrupted", dismiss = true)
        }
    }

    // The explicit screen-lock retry can recover even when the biometric prompt is failing.
    @Suppress("DEPRECATION")
    private fun showScreenLock(attempt: Attempt) {
        val activity = attempt.activity
        val intent = activity.getSystemService(KeyguardManager::class.java)
            ?.createConfirmDeviceCredentialIntent(attempt.title, null)
        if (intent == null) {
            finish(attempt, "unavailable")
            return
        }
        val request = nextRequestCode++
        if (nextRequestCode >= 60000) nextRequestCode = 42000
        attempt.requestCode = request
        activity.startActivityForResult(intent, request)
    }

    private fun onError(attempt: Attempt, phase: Int, code: Int) {
        if (active !== attempt || attempt.phase != phase) return
        val canTryCredential = when (code) {
            BiometricPrompt.ERROR_HW_UNAVAILABLE, BiometricPrompt.ERROR_HW_NOT_PRESENT,
            BiometricPrompt.ERROR_NO_BIOMETRICS, BiometricPrompt.ERROR_LOCKOUT,
            BiometricPrompt.ERROR_LOCKOUT_PERMANENT, BiometricPrompt.ERROR_NEGATIVE_BUTTON -> true
            else -> false
        }
        if (canTryCredential && !attempt.pinOnly) {
            attempt.pinOnly = true
            attempt.phase++
            attempt.cancelPrompt = null
            main.post { if (active === attempt) show(attempt) }
            return
        }
        val outcome = when (code) {
            BiometricPrompt.ERROR_USER_CANCELED -> "cancelled"
            BiometricPrompt.ERROR_TIMEOUT -> "timed_out"
            BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL -> "unavailable"
            else -> "interrupted"
        }
        finish(attempt, outcome)
    }

    fun activityResult(requestCode: Int, resultCode: Int) {
        val attempt = active ?: return
        if (attempt.requestCode == requestCode) {
            finish(attempt, if (resultCode == Activity.RESULT_OK) "success" else "cancelled")
        }
    }

    fun cancel() {
        main.post { active?.let { finish(it, "cancelled", dismiss = true) } }
    }

    private fun finish(attempt: Attempt, outcome: String, dismiss: Boolean = false) {
        if (active !== attempt) return
        active = null
        attempt.timeout?.let(main::removeCallbacks)
        if (dismiss) {
            runCatching { attempt.cancelPrompt?.invoke() }
            runCatching { attempt.requestCode?.let(attempt.activity::finishActivity) }
        }
        attempt.promise.resolve(outcome)
    }
}
