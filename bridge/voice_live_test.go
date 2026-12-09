package main

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

type liveVoicePipe struct{ conn net.Conn }

func (p *liveVoicePipe) Accept() (net.Conn, error) {
	if p.conn == nil {
		return nil, net.ErrClosed
	}
	conn := p.conn
	p.conn = nil
	return conn, nil
}

func (p *liveVoicePipe) Addr() net.Addr { return &net.TCPAddr{} }
func (p *liveVoicePipe) Close() error   { return nil }

func TestLiveVoiceWebSocketStreamsAudioInBothDirections(t *testing.T) {
	for _, mode := range []string{"haru", "nemotron", "realtime"} {
		t.Run(mode, func(t *testing.T) {
			client, remote := net.Pipe()
			defer client.Close()
			defer remote.Close()
			_ = client.SetDeadline(time.Now().Add(3 * time.Second))
			_ = remote.SetDeadline(time.Now().Add(3 * time.Second))
			samples := 1920
			if mode == "haru" {
				samples = 3200
			}
			audio := base64.StdEncoding.EncodeToString(make([]byte, samples*2))
			serverDone := make(chan struct{})
			handler := websocket.Handler(func(ws *websocket.Conn) {
				defer close(serverDone)
				var incoming event
				if websocket.JSON.Send(ws, event{"type": "session.created"}) != nil ||
					websocket.JSON.Receive(ws, &incoming) != nil || incoming["type"] != "session.update" ||
					websocket.JSON.Send(ws, event{"type": "session.updated"}) != nil {
					t.Error("incompatible session handshake")
					return
				}
				for sequence := 0; sequence < 2; sequence++ {
					incoming = nil
					if websocket.JSON.Receive(ws, &incoming) != nil || incoming["audio"] != audio {
						t.Error("missing microphone audio")
						return
					}
					if mode == "haru" && incoming["sglang"].(map[string]any)["seq"] != float64(sequence) {
						t.Errorf("incorrect Haru microphone frame %d", sequence)
						return
					}
					if sequence == 0 && websocket.JSON.Send(ws, event{"type": "response.output_audio.delta", "delta": audio}) != nil {
						t.Error("could not stream playback while the microphone is active")
						return
					}
				}
				_ = websocket.JSON.Send(ws, event{"type": "session.end"})
			})
			go http.Serve(&liveVoicePipe{conn: remote}, handler)
			config, err := websocket.NewConfig("ws://voice.test/v1/realtime", "http://voice.test")
			if err != nil {
				t.Fatal(err)
			}
			ws, err := websocket.NewClient(config, client)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			live := &liveVoiceSession{frames: make(chan string, 2)}
			done := make(chan struct{})
			events := make(chan event, 4)
			go func() {
				defer close(done)
				live.stream(ctx, cancel, ws, liveVoiceProfile{Protocol: mode}, "", func(kind string, fields event) {
					fields["type"] = kind
					events <- fields
				})
			}()
			next := func() event {
				t.Helper()
				select {
				case message := <-events:
					return message
				case <-ctx.Done():
					t.Fatal("timed out waiting for realtime event")
					return nil
				}
			}
			if ready := next(); ready["type"] != "voice_live_ready" || ready["frame_samples"] != samples {
				t.Fatalf("unexpected realtime handshake %v", ready)
			}
			live.frames <- audio
			if playback := next(); playback["type"] != "voice_live_audio" || playback["data"] != audio {
				t.Fatalf("unexpected streamed playback %v", playback)
			}
			live.frames <- audio
			<-serverDone
			<-done
		})
	}
}

func TestLiveVoiceProfilesMatchTheServerProtocols(t *testing.T) {
	base := liveVoiceProfile{Endpoint: "http://192.168.1.2:8000", Protocol: "haru", Instructions: "Speak plainly."}
	haru, ok := normalizeLiveVoice(base, liveVoiceProfile{}, false)
	if !ok || haru.Endpoint != "ws://192.168.1.2:8000/v1/realtime" {
		t.Fatalf("invalid Haru endpoint: %v", haru.Endpoint)
	}
	session := liveVoiceUpdate(haru, "sample")["session"].(event)
	extra := session["sglang"].(event)
	if session["instructions"] != base.Instructions || extra["reference_audio"].(event)["data"] != "sample" {
		t.Fatalf("invalid Haru handshake: %v", session)
	}
	if input := liveVoiceInput("haru", "frame", 7); input["sglang"].(event)["seq"] != 7 || input["audio"] != "frame" {
		t.Fatalf("Haru audio requires a sequence number: %v", input)
	}
	base.Protocol, base.Endpoint = "nemotron", "https://voice.example:9070/realtime"
	nemotron, ok := normalizeLiveVoice(base, liveVoiceProfile{}, false)
	if !ok || nemotron.Endpoint != "wss://voice.example:9070/realtime" ||
		liveVoiceUpdate(nemotron, "")["session"].(event)["sglang"] != nil ||
		liveVoiceInput("nemotron", "frame", 0)["sglang"] != nil {
		t.Fatal("Nemotron should use the standard realtime PCM events")
	}
	base.APIKey, base.Endpoint = "test-key", "ws://192.168.1.2:9070"
	if _, ok := normalizeLiveVoice(base, liveVoiceProfile{}, false); ok {
		t.Fatal("accepted a token for a cleartext socket")
	}
}

func TestHaruReferenceIsConfinedToWorkspace(t *testing.T) {
	workspace := t.TempDir()
	wav := append([]byte("RIFF0000WAVE"), make([]byte, 48)...)
	if err := os.WriteFile(filepath.Join(workspace, "voice.wav"), wav, 0600); err != nil {
		t.Fatal(err)
	}
	encoded, err := haruReference(workspace, "voice.wav")
	if err != nil || encoded != base64.StdEncoding.EncodeToString(wav) {
		t.Fatalf("failed to include the workspace reference WAV: %v", err)
	}
	if _, err = haruReference(workspace, "../outside.wav"); err == nil {
		t.Fatal("allowed reference outside the workspace")
	}
}
