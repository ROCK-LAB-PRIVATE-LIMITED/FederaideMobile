package com.federaide.terminal

import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.log10
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin

/** Maps the last 32 ms of PCM to the composer's 24 logarithmic frequency bands. */
internal class VoiceSpectrum(private val sampleRate: Int) {
    companion object {
        private const val sampleCount = 512
        const val windowBytes = sampleCount * 2
        private const val bandCount = 24
    }

    private val real = DoubleArray(sampleCount)
    private val imaginary = DoubleArray(sampleCount)
    private val window = DoubleArray(sampleCount) { 0.5 - 0.5 * cos(2 * PI * it / (sampleCount - 1)) }
    private val reverseIndex = IntArray(sampleCount) {
        Integer.reverse(it) ushr Integer.numberOfLeadingZeros(sampleCount - 1)
    }
    private val co = DoubleArray(sampleCount / 2) { cos(-2 * PI * it / sampleCount) }
    private val si = DoubleArray(sampleCount / 2) { sin(-2 * PI * it / sampleCount) }
    private val bandEdges = IntArray(bandCount + 1) { band ->
        (125 * 2.0.pow(band / 4.0) * sampleCount / sampleRate).roundToInt()
            .coerceIn(1, sampleCount / 2)
    }

    fun measure(pcm: ByteArray, count: Int): List<Int> {
        val start = count - windowBytes
        for (i in 0 until sampleCount) {
            val offset = start + 2 * i
            val sample = (pcm[offset].toInt() and 0xff) or (pcm[offset + 1].toInt() shl 8)
            real[reverseIndex[i]] = sample * window[i]
            imaginary[reverseIndex[i]] = 0.0
        }
        var size = 2
        while (size <= sampleCount) {
            val half = size / 2
            for (base in 0 until sampleCount step size) {
                for (bin in 0 until half) {
                    val left = base + bin
                    val right = left + half
                    val phase = bin * (sampleCount / size)
                    val re = real[right] * co[phase] - imaginary[right] * si[phase]
                    val im = real[right] * si[phase] + imaginary[right] * co[phase]
                    real[right] = real[left] - re
                    imaginary[right] = imaginary[left] - im
                    real[left] += re
                    imaginary[left] += im
                }
            }
            size *= 2
        }
        return List(bandCount) { band ->
            val first = bandEdges[band]
            val last = maxOf(first + 1, bandEdges[band + 1])
            var peak = 0.0
            for (bin in first until last) {
                peak = maxOf(peak, hypot(real[bin], imaginary[bin]))
            }
            val decibels = 20 * log10(peak * (4.0 / (sampleCount * 32768.0)))
            ((decibels + 72) / 52).coerceIn(0.0, 1.0).times(255).roundToInt()
        }
    }
}
