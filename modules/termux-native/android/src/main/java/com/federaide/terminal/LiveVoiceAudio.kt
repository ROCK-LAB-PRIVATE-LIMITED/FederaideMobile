package com.federaide.terminal

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaRecorder
import android.media.audiofx.AcousticEchoCanceler
import android.util.Base64
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread

internal class LiveVoiceAudio {
    private class Stream(val id: String, val mic: AudioRecord, val speaker: AudioTrack) {
        val playback = ArrayBlockingQueue<ByteArray>(12)
        @Volatile var stopping = false
    }

    @Volatile private var stream: Stream? = null

    @Suppress("MissingPermission")
    @Synchronized
    fun start(id: String, inputRate: Int, outputRate: Int, samples: Int, emit: (String) -> Unit, failed: () -> Unit) {
        require(inputRate in 8000..48000 && outputRate in 8000..48000 && samples in 160..4800)
        stop()
        val inEncoding = AudioFormat.ENCODING_PCM_16BIT
        val frame = samples * 2
        val micSize = AudioRecord.getMinBufferSize(inputRate, AudioFormat.CHANNEL_IN_MONO, inEncoding)
        val speakerSize = AudioTrack.getMinBufferSize(outputRate, AudioFormat.CHANNEL_OUT_MONO, inEncoding)
        check(micSize > 0 && speakerSize > 0)
        val mic = AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, inputRate, AudioFormat.CHANNEL_IN_MONO,
            inEncoding, maxOf(micSize, frame * 2))
        val speaker = try {
            AudioTrack.Builder()
                .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
                .setAudioFormat(AudioFormat.Builder().setEncoding(inEncoding).setSampleRate(outputRate)
                    .setChannelMask(AudioFormat.CHANNEL_OUT_MONO).build())
                .setTransferMode(AudioTrack.MODE_STREAM)
                .setBufferSizeInBytes(maxOf(speakerSize, outputRate / 5))
                .build()
        } catch (error: Exception) {
            mic.release()
            throw error
        }
        val echo = runCatching { AcousticEchoCanceler.create(mic.audioSessionId) }.getOrNull()
        runCatching { echo?.enabled = true }
        try {
            check(mic.state == AudioRecord.STATE_INITIALIZED && speaker.state == AudioTrack.STATE_INITIALIZED)
            mic.startRecording()
            check(mic.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            speaker.play()
        } catch (error: Exception) {
            echo?.release()
            mic.release()
            speaker.release()
            throw error
        }
        val active = Stream(id, mic, speaker)
        stream = active
        thread(name = "FederaideLiveMic") {
            try {
                val pcm = ByteArray(frame)
                var offset = 0
                while (!active.stopping) {
                    val read = mic.read(pcm, offset, frame - offset, AudioRecord.READ_BLOCKING)
                    check(read > 0)
                    offset += read
                    if (offset == frame) {
                        if (!active.stopping) emit(Base64.encodeToString(pcm, Base64.NO_WRAP))
                        offset = 0
                    }
                }
            } catch (_: Exception) {
                if (!active.stopping) failed()
            } finally {
                echo?.release()
                mic.release()
            }
        }
        thread(name = "FederaideLiveSpeaker") {
            try {
                while (!active.stopping) {
                    val pcm = active.playback.poll(100, TimeUnit.MILLISECONDS) ?: continue
                    var offset = 0
                    while (!active.stopping && offset < pcm.size) {
                        val count = speaker.write(pcm, offset, pcm.size - offset, AudioTrack.WRITE_BLOCKING)
                        check(count > 0)
                        offset += count
                    }
                }
            } catch (_: Exception) {
                if (!active.stopping) failed()
            } finally {
                speaker.release()
            }
        }
    }

    fun offer(id: String, data: String) {
        val active = stream?.takeIf { it.id == id } ?: return
        require(data.length <= (1 shl 18))
        val pcm = Base64.decode(data, Base64.DEFAULT)
        require(pcm.isNotEmpty() && pcm.size % 2 == 0)
        if (!active.playback.offer(pcm)) {
            active.playback.poll()
            active.playback.offer(pcm)
        }
    }

    @Synchronized
    fun flush(id: String) {
        val active = stream?.takeIf { it.id == id } ?: return
        active.playback.clear()
        runCatching {
            active.speaker.pause()
            active.speaker.flush()
            active.speaker.play()
        }
    }

    @Synchronized
    fun stop(id: String? = null) {
        val active = stream?.takeIf { id == null || it.id == id } ?: return
        active.stopping = true
        stream = null
        active.playback.clear()
        runCatching { active.mic.stop() }
        runCatching { active.speaker.pause(); active.speaker.flush(); active.speaker.stop() }
    }
}
