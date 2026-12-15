package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gotd/td/tg"
)

func speechEngine(requested string) (string, error) {
	engine := strings.ToLower(os.Getenv("TELEGRAM_TRANSCRIBE_ENGINE"))
	switch env("TELEGRAM_TRANSCRIBE", "on-demand") {
	case "on-demand", "auto":
	default:
		return "", denied
	}
	if engine == "" || requested != "" && engine != requested {
		return "", actionError("Transcription requires a matching TELEGRAM_TRANSCRIBE_ENGINE on the server.")
	}
	switch engine {
	case "telegram", "whisper", "openai", "groq":
		return engine, nil
	}
	return "", invalid
}
func (r *request) transcribe() (any, error) {
	engine, e := speechEngine(r.Engine)
	if e != nil {
		return nil, e
	}
	msg, e := r.one(r.MessageID)
	if e != nil {
		return nil, e
	}
	media, ok := msg.Media.(*tg.MessageMediaDocument)
	if !ok || !media.Voice && !media.Round || media.TTLSeconds != 0 {
		return nil, invalid
	}
	if engine == "telegram" {
		v, e := r.api.MessagesTranscribeAudio(r.ctx, &tg.MessagesTranscribeAudioRequest{Peer: r.dst, MsgID: r.MessageID})
		if e != nil {
			return nil, e
		}
		return object{"engine": engine, "text": cleanText(v.Text), "pending": v.Pending, "transcription_id": strconv.FormatInt(v.TranscriptionID, 10)}, nil
	}
	a, e := mediaInfo(msg.Media)
	if e != nil {
		return nil, e
	}
	data, e := r.readAttachment(a, 100<<20)
	if e != nil {
		return nil, e
	}
	audio, e := runMedia(r.ctx, data, 80<<20, "ffmpeg", "-v", "error", "-protocol_whitelist", "pipe", "-format_whitelist", "ogg,mov,matroska,webm,mp3,wav", "-i", "pipe:0", "-vn", "-ac", "1", "-ar", "16000", "-b:a", "48k", "-f", "mp3", "pipe:1")
	if e != nil {
		return nil, e
	}
	return r.speech(engine, audio)
}
func (r *request) speech(engine string, audio []byte) (any, error) {
	if len(audio) == 0 {
		return nil, invalid
	}
	language := os.Getenv("TELEGRAM_TRANSCRIBE_LANGUAGE")
	if engine == "whisper" {
		dir, e := os.MkdirTemp("", "telegram-voice-*")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "audio.mp3")
		if e = os.WriteFile(file, audio, 0600); e != nil {
			return nil, e
		}
		args := []string{file, "--model", env("TELEGRAM_TRANSCRIBE_WHISPER_MODEL", "small"), "--output_dir", dir, "--output_format", "txt", "--verbose", "False"}
		if language != "" {
			args = append(args, "--language", language)
		}
		if _, e = runMedia(r.ctx, nil, 1<<20, "whisper", args...); e != nil {
			return nil, e
		}
		b, e := os.ReadFile(filepath.Join(dir, "audio.txt"))
		if e != nil {
			return nil, e
		}
		return object{"engine": engine, "text": cleanText(string(b))}, nil
	}
	var endpoint, model, key string
	switch engine {
	case "openai":
		endpoint = strings.TrimRight(os.Getenv("TELEGRAM_TRANSCRIBE_OPENAI_URL"), "/")
		if !strings.HasSuffix(endpoint, "/audio/transcriptions") {
			endpoint += "/audio/transcriptions"
		}
		model = env("TELEGRAM_TRANSCRIBE_OPENAI_MODEL", "whisper-1")
		key = os.Getenv("TELEGRAM_TRANSCRIBE_OPENAI_API_KEY")
	case "groq":
		endpoint = "https://api.groq.com/openai/v1/audio/transcriptions"
		model = "whisper-large-v3-turbo"
		key = os.Getenv("GROQ_API_KEY")
		if key == "" {
			return nil, actionError("GROQ_API_KEY is missing.")
		}
	default:
		return nil, invalid
	}
	u, e := url.Parse(endpoint)
	if e != nil || u.User != nil || u.Host == "" || u.Scheme != "https" && !(u.Scheme == "http" && allowed(u.Host, "", false)) {
		return nil, denied
	}
	limit, e := strconv.Atoi(env("TELEGRAM_TRANSCRIBE_"+strings.ToUpper(engine)+"_MAX_MB", "25"))
	if e != nil || limit < 1 || len(audio) > megabytes(limit) {
		return nil, denied
	}
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for name, val := range map[string]string{"model": model, "response_format": "json", "language": language} {
		if val != "" {
			if e = form.WriteField(name, val); e != nil {
				return nil, e
			}
		}
	}
	part, e := form.CreateFormFile("file", "audio.mp3")
	if e != nil {
		return nil, e
	}
	if _, e = part.Write(audio); e != nil {
		return nil, e
	}
	if e = form.Close(); e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(r.ctx, http.MethodPost, endpoint, &buf)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	timeout, e := seconds("TELEGRAM_TRANSCRIBE_TIMEOUT", 120)
	if e != nil || timeout <= 0 {
		return nil, invalid
	}
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, actionError("Transcription service refused the request.")
	}
	var result struct {
		Text string `json:"text"`
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result); e != nil {
		return nil, e
	}
	return object{"engine": engine, "text": cleanText(result.Text)}, nil
}
func megabytes(n int) int { return min(n, 4096) << 20 }

func (r *request) video(info attachment) (any, error) {
	limit, e := strconv.Atoi(env("TELEGRAM_VIDEO_MAX_MB", "200"))
	if e != nil || limit < 1 || !strings.HasPrefix(info.MIME, "video/") {
		return nil, invalid
	}
	dir, e := os.MkdirTemp("", "telegram-video-*")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "input")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, e
	}
	e = r.fetch(info, int64(megabytes(limit)), f)
	closeErr := f.Close()
	if e != nil {
		return nil, e
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return r.frames(path)
}
func (r *request) frames(path string) (any, error) {
	n := def(r.MaxFrames, 8)
	if n < 1 || n > 16 || r.Start < 0 {
		return nil, invalid
	}
	base := []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,matroska,webm,avi,mpeg,mpegts", "-max_pixels", "35389440"}
	b, e := runMedia(r.ctx, nil, 1<<20, "ffprobe", append(base, "-show_entries", "format=duration:stream=codec_type,width,height", "-of", "json", path)...)
	if e != nil {
		return nil, e
	}
	var meta struct {
		Format  struct{ Duration string }
		Streams []struct {
			Width, Height int
			Type          string `json:"codec_type"`
		}
	}
	if json.Unmarshal(b, &meta) != nil {
		return nil, invalid
	}
	duration, e := strconv.ParseFloat(meta.Format.Duration, 64)
	if e != nil || math.IsInf(duration, 0) || math.IsNaN(duration) || duration <= 0 {
		return nil, invalid
	}
	width, height := 0, 0
	audio := false
	for _, s := range meta.Streams {
		if s.Type == "audio" {
			audio = true
		}
		if s.Type == "video" && width == 0 {
			width, height = s.Width, s.Height
		}
	}
	if height <= 0 || width <= 0 || width > 35389440/height {
		return nil, invalid
	}
	end := duration
	if r.End != nil {
		end = min(end, *r.End)
	}
	if end <= r.Start {
		return nil, invalid
	}
	timestamps := []float64{}
	for i := 0; i < n; i++ {
		pos := r.Start + (end-r.Start)*float64(i)/float64(n)
		args := append(base, "-ss", secondsArg(pos), "-i", path, "-an", "-frames:v", "1", "-vf", "scale=960:720:force_original_aspect_ratio=decrease", "-threads", "1", "-f", "image2pipe", "-c:v", "mjpeg", "pipe:1")
		img, e := runMedia(r.ctx, nil, 4<<20, "ffmpeg", args...)
		if e != nil {
			return nil, e
		}
		if len(img) == 0 {
			continue
		}
		if _, e = r.showImage(img); e != nil {
			return nil, e
		}
		timestamps = append(timestamps, pos)
	}
	if len(timestamps) == 0 {
		return nil, invalid
	}
	result := object{"duration": duration, "width": width, "height": height, "frame_seconds": timestamps, "audio": audio}
	if audio && flagOr(r.Transcribe, true) {
		engine, err := speechEngine("")
		if err == nil && engine != "telegram" {
			clip, e := runMedia(r.ctx, nil, 80<<20, "ffmpeg", append(base, "-ss", secondsArg(r.Start), "-t", secondsArg(end-r.Start), "-i", path, "-vn", "-ac", "1", "-ar", "16000", "-b:a", "48k", "-f", "mp3", "pipe:1")...)
			if e == nil {
				result["transcript"], e = r.speech(engine, clip)
			}
			if e != nil {
				result["transcription_error"] = safeError(r.name, e)
			}
		} else {
			result["transcription"] = "No video transcription engine enabled"
		}
	}
	return result, nil
}
