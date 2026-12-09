package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

type liveVoiceProfile struct {
	Endpoint     string `json:"endpoint"`
	Protocol     string `json:"protocol"`
	Model        string `json:"model,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	Reference    string `json:"reference,omitempty"`
	APIKey       string `json:"api_key,omitempty"`
}

func (p liveVoiceProfile) public() event {
	return event{"endpoint": p.Endpoint, "protocol": p.Protocol, "model": p.Model,
		"instructions": p.Instructions, "reference": p.Reference, "has_key": p.APIKey != ""}
}

func normalizeLiveVoice(p, previous liveVoiceProfile, clearKey bool) (liveVoiceProfile, bool) {
	p.Endpoint = strings.TrimSpace(p.Endpoint)
	p.Model = strings.TrimSpace(p.Model)
	p.APIKey = strings.TrimSpace(p.APIKey)
	if p.Protocol != "haru" && p.Protocol != "nemotron" && p.Protocol != "realtime" {
		return p, false
	}
	if len(p.Endpoint) > 2048 || len(p.Model) > 200 || len(p.Instructions) > 16000 ||
		len(p.APIKey) > 2048 || len(p.Reference) > 2048 || strings.ContainsAny(p.APIKey, "\r\n") {
		return p, false
	}
	u, err := url.Parse(p.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return p, false
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return p, false
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" || u.Path == "/v1" {
		u.Path = "/v1/realtime"
	}
	u.RawPath = ""
	p.Endpoint = u.String()
	if clearKey {
		p.APIKey = ""
	} else if p.APIKey == "" && p.Endpoint == previous.Endpoint && p.Protocol == previous.Protocol {
		p.APIKey = previous.APIKey
	}
	if p.Protocol != "haru" {
		p.Reference = ""
	}
	return p, u.Scheme == "wss" || p.APIKey == ""
}

func haruReference(workspace, path string) (string, error) {
	path, err := ideWorkspacePath(workspace, path)
	if err != nil || !strings.EqualFold(filepath.Ext(path), ".wav") {
		return "", os.ErrInvalid
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", os.ErrInvalid
	}
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	audio, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(audio) <= 44 || len(audio) > 1<<20 || string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		return "", os.ErrInvalid
	}
	return base64.StdEncoding.EncodeToString(audio), nil
}

type liveVoiceSession struct {
	id, team, chat string
	frames         chan string
	stop           chan struct{}
	done           chan struct{}
	stopOnce       sync.Once
}

func (live *liveVoiceSession) end() { live.stopOnce.Do(func() { close(live.stop) }) }

func (b *bridge) handleLiveVoice(req request) event {
	team := b.engine.Paths.TeamDir()
	chat := b.engine.Sessions.CurrentSessionID()
	switch req.Action {
	case "voice_live_frame", "voice_live_stop":
		live := b.liveVoice
		if live == nil || live.id != req.Value {
			return event{"ok": true}
		}
		if req.Action == "voice_live_stop" || team != live.team || chat != live.chat {
			live.end()
			return event{"ok": true}
		}
		if len(req.Data) <= 11000 {
			select {
			case <-live.done:
			case <-live.stop:
			case live.frames <- req.Data:
			default:
				live.end()
				return failure("voice_live_slow", nil)
			}
		}
		return event{"ok": true}
	}
	keys := b.engine.Keystore
	key := voiceSettingsKey(team)
	settings, err := readVoiceSettings(keys, key)
	if err != nil {
		return failure("voice_failed", nil)
	}
	switch req.Action {
	case "voice_live_get":
		return event{"ok": true, "team": team, "profile": settings.Live.public()}
	case "voice_live_save":
		var profile liveVoiceProfile
		if req.Path != team || json.Unmarshal(req.Settings, &profile) != nil {
			return failure("voice_invalid", nil)
		}
		profile, ok := normalizeLiveVoice(profile, settings.Live, req.Purge)
		if !ok {
			return failure("voice_invalid", nil)
		}
		settings.Live = profile
		raw, err := json.Marshal(settings)
		defer clear(raw)
		if err != nil || keys.SetSecret(key, raw) != nil {
			return failure("voice_failed", nil)
		}
		return event{"ok": true, "team": team, "profile": profile.public()}
	case "voice_live_start":
		if req.SessionID != chat || req.Path != team || req.Value == "" {
			return failure("voice_context_changed", nil)
		}
		if settings.Live.Endpoint == "" {
			return failure("voice_unconfigured", nil)
		}
		if b.liveVoice != nil {
			select {
			case <-b.liveVoice.done:
			default:
				return failure("voice_busy", nil)
			}
		}
		var reference string
		if settings.Live.Reference != "" {
			reference, err = haruReference(b.engine.Paths.WorkspaceDir(), settings.Live.Reference)
			if err != nil {
				return failure("voice_live_reference_invalid", nil)
			}
		}
		live := &liveVoiceSession{id: req.Value, team: team, chat: chat,
			frames: make(chan string, 12), stop: make(chan struct{}), done: make(chan struct{})}
		b.liveVoice = live
		go live.run(b.ctx, settings.Live, reference, b.hooks.emit)
		return event{"ok": true, "pending": true}
	}
	return failure("voice_invalid", nil)
}

func liveVoiceUpdate(p liveVoiceProfile, reference string) event {
	session := event{"type": "realtime"}
	if p.Instructions != "" {
		session["instructions"] = p.Instructions
	}
	if p.Protocol == "haru" {
		session["output_modalities"] = []string{"audio"}
		if reference != "" {
			session["sglang"] = event{"reference_audio": event{"media_type": "audio/wav", "data": reference}}
		}
	}
	return event{"type": "session.update", "event_id": "configure", "session": session}
}

func liveVoiceInput(protocol, audio string, sequence int) event {
	frame := event{"type": "input_audio_buffer.append", "audio": audio}
	if protocol == "haru" {
		frame["sglang"] = event{"seq": sequence}
	}
	return frame
}

type liveAudioFormat struct {
	Rate int `json:"rate"`
}

type liveVoiceMessage struct {
	Type       string `json:"type"`
	Delta      string `json:"delta"`
	Transcript string `json:"transcript"`
	Session    struct {
		Audio struct {
			Input  struct{ Format liveAudioFormat } `json:"input"`
			Output struct{ Format liveAudioFormat } `json:"output"`
		} `json:"audio"`
	} `json:"session"`
	Response struct {
		Status string `json:"status"`
	} `json:"response"`
}

func liveAudioRate(rate int) int {
	if rate >= 8000 && rate <= 48000 {
		return rate
	}
	return 24000
}

func (live *liveVoiceSession) run(parent context.Context, p liveVoiceProfile, reference string, emit func(event)) {
	defer close(live.done)
	send := func(kind string, data event) {
		data["type"], data["value"] = kind, live.id
		emit(data)
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		select {
		case <-live.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	u, _ := url.Parse(p.Endpoint)
	if p.Model != "" {
		query := u.Query()
		query.Set("model", p.Model)
		u.RawQuery = query.Encode()
	}
	origin := "http://" + u.Host
	if u.Scheme == "wss" {
		origin = "https://" + u.Host
	}
	cfg, err := websocket.NewConfig(u.String(), origin)
	if err != nil {
		send("voice_live_closed", event{"code": "voice_invalid"})
		return
	}
	cfg.Dialer = &net.Dialer{Timeout: 10 * time.Second}
	if p.APIKey != "" {
		cfg.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	dial, stopDial := context.WithTimeout(ctx, 12*time.Second)
	conn, err := cfg.DialContext(dial)
	stopDial()
	if err != nil {
		if ctx.Err() == nil {
			send("voice_live_closed", event{"code": "voice_network"})
		}
		return
	}
	conn.MaxPayloadBytes = 1 << 20
	stopSocket := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
		_ = conn.Close()
	})
	defer stopSocket()
	defer conn.Close()
	defer func() {
		_ = conn.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
		if ctx.Err() == nil {
			send("voice_live_closed", event{})
		}
	}()
	live.stream(ctx, cancel, conn, p, reference, send)
}

func (live *liveVoiceSession) stream(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, p liveVoiceProfile, reference string, send func(string, event)) {
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	var message liveVoiceMessage
	if websocket.JSON.Receive(conn, &message) != nil || message.Type != "session.created" {
		if ctx.Err() == nil {
			send("voice_live_error", event{"code": "voice_live_protocol"})
		}
		return
	}
	inputRate := liveAudioRate(message.Session.Audio.Input.Format.Rate)
	outputRate := liveAudioRate(message.Session.Audio.Output.Format.Rate)
	if websocket.JSON.Send(conn, liveVoiceUpdate(p, reference)) != nil {
		return
	}
	for {
		message = liveVoiceMessage{}
		if websocket.JSON.Receive(conn, &message) != nil || message.Type == "error" {
			if ctx.Err() == nil {
				send("voice_live_error", event{"code": "voice_live_protocol"})
			}
			return
		}
		if message.Type == "session.updated" {
			break
		}
	}
	if message.Session.Audio.Input.Format.Rate > 0 {
		inputRate = liveAudioRate(message.Session.Audio.Input.Format.Rate)
	}
	if message.Session.Audio.Output.Format.Rate > 0 {
		outputRate = liveAudioRate(message.Session.Audio.Output.Format.Rate)
	}
	frameSamples := inputRate * 80 / 1000
	if p.Protocol == "haru" {
		inputRate, outputRate, frameSamples = 24000, 24000, 3200
	}
	_ = conn.SetDeadline(time.Time{})
	go func() {
		for seq := 0; ; seq++ {
			select {
			case <-ctx.Done():
				return
			case audio := <-live.frames:
				pcm, err := base64.StdEncoding.DecodeString(audio)
				if err != nil || len(pcm) != frameSamples*2 {
					send("voice_live_error", event{"code": "voice_live_protocol"})
					cancel()
					return
				}
				_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
				if websocket.JSON.Send(conn, liveVoiceInput(p.Protocol, audio, seq)) != nil {
					if ctx.Err() == nil {
						send("voice_live_error", event{"code": "voice_network"})
					}
					cancel()
					return
				}
			}
		}
	}()
	send("voice_live_ready", event{"input_rate": inputRate, "output_rate": outputRate, "frame_samples": frameSamples})
	for {
		message = liveVoiceMessage{}
		if websocket.JSON.Receive(conn, &message) != nil || ctx.Err() != nil {
			return
		}
		switch message.Type {
		case "response.output_audio.delta", "response.audio.delta":
			if len(message.Delta) <= 1<<18 {
				send("voice_live_audio", event{"data": message.Delta})
			}
		case "response.output_audio_transcript.delta", "response.audio_transcript.delta", "response.output_text.delta", "response.text.delta":
			send("voice_live_text", event{"text": message.Delta})
		case "response.done":
			if message.Response.Status == "cancelled" || message.Response.Status == "canceled" || message.Response.Status == "interrupted" {
				send("voice_live_flush", event{})
			}
		case "error":
			send("voice_live_error", event{"code": "voice_provider_error"})
			return
		case "session.end", "session.closed":
			return
		}
	}
}
