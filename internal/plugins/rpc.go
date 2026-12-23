package plugins

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// MaxFrameBytes enforces the 16 MiB hard ceiling on stdio JSON-RPC frames (04-plugin-api.md §2.1).
	MaxFrameBytes = 16 * 1024 * 1024
	// MaxHeaderLineBytes prevents unbounded header line memory exhaustion.
	MaxHeaderLineBytes = 8 * 1024
	// MaxHeaderCount caps the number of headers per frame.
	MaxHeaderCount = 16
	// MaxBlobReadChunkBytes caps single host/readBlob chunk reads to 256 KiB (04-plugin-api.md §6).
	MaxBlobReadChunkBytes = 256 * 1024
)

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

func (m rpcMessage) hasID() bool {
	trimmed := bytes.TrimSpace(m.ID)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func normalizeRPCID(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		return "s:" + s
	}
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&n); err == nil {
		return "n:" + n.String()
	}
	return "r:" + string(trimmed)
}

// FrameReader reads strict LSP-style Content-Length framed JSON-RPC 2.0 messages.
// Any stray stdout text, malformed header, or frame > 16 MiB fails fast with ErrFramingViolation.
type FrameReader struct {
	br *bufio.Reader
}

func NewFrameReader(r io.Reader) *FrameReader {
	return &FrameReader{br: bufio.NewReaderSize(r, 64*1024)}
}

func (fr *FrameReader) ReadMessage() (rpcMessage, error) {
	contentLength := -1
	headerCount := 0

	for {
		line, err := readBoundedLine(fr.br, MaxHeaderLineBytes)
		if err != nil {
			if errors.Is(err, io.EOF) && headerCount == 0 && len(line) == 0 {
				return rpcMessage{}, io.EOF
			}
			if errors.Is(err, io.EOF) {
				return rpcMessage{}, fmt.Errorf("%w: truncated frame header", ErrFramingViolation)
			}
			return rpcMessage{}, err
		}

		// Strip trailing \r\n or \n.
		trimmed := strings.TrimRight(line, "\r\n")
		if trimmed == "" {
			if headerCount == 0 {
				return rpcMessage{}, fmt.Errorf("%w: unexpected blank line before Content-Length header", ErrFramingViolation)
			}
			break
		}

		headerCount++
		if headerCount > MaxHeaderCount {
			return rpcMessage{}, fmt.Errorf("%w: too many frame headers", ErrFramingViolation)
		}

		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			return rpcMessage{}, fmt.Errorf("%w: malformed header or stray stdout output: %q", ErrFramingViolation, truncatePreview(trimmed, 80))
		}
		name := strings.TrimSpace(trimmed[:colon])
		val := strings.TrimSpace(trimmed[colon+1:])

		switch strings.ToLower(name) {
		case "content-length":
			if val == "" {
				return rpcMessage{}, fmt.Errorf("%w: empty Content-Length", ErrFramingViolation)
			}
			n, parseErr := strconv.Atoi(val)
			if parseErr != nil || n < 0 {
				return rpcMessage{}, fmt.Errorf("%w: invalid Content-Length %q", ErrFramingViolation, val)
			}
			if n > MaxFrameBytes {
				return rpcMessage{}, fmt.Errorf("%w: Content-Length %d exceeds 16 MiB cap", ErrFramingViolation, n)
			}
			if contentLength >= 0 && contentLength != n {
				return rpcMessage{}, fmt.Errorf("%w: conflicting duplicate Content-Length headers", ErrFramingViolation)
			}
			contentLength = n
		case "content-type":
			// Optional LSP Content-Type header permitted.
		default:
			return rpcMessage{}, fmt.Errorf("%w: unexpected header %q (possible stray stdout)", ErrFramingViolation, truncatePreview(name, 40))
		}
	}

	if contentLength <= 0 {
		return rpcMessage{}, fmt.Errorf("%w: missing or zero Content-Length header", ErrFramingViolation)
	}

	payload := make([]byte, contentLength)
	if _, err := io.ReadFull(fr.br, payload); err != nil {
		return rpcMessage{}, fmt.Errorf("%w: incomplete frame payload: %v", ErrFramingViolation, err)
	}

	var msg rpcMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		return rpcMessage{}, fmt.Errorf("%w: invalid JSON-RPC payload: %v", ErrFramingViolation, err)
	}
	if msg.JSONRPC != "2.0" {
		return rpcMessage{}, fmt.Errorf("%w: invalid jsonrpc version %q", ErrFramingViolation, msg.JSONRPC)
	}
	return msg, nil
}

func readBoundedLine(br *bufio.Reader, maxLen int) (string, error) {
	var buf bytes.Buffer
	for {
		b, err := br.ReadByte()
		if err != nil {
			return buf.String(), err
		}
		buf.WriteByte(b)
		if b == '\n' {
			return buf.String(), nil
		}
		if buf.Len() > maxLen {
			return "", fmt.Errorf("%w: header line exceeds %d bytes", ErrFramingViolation, maxLen)
		}
	}
}

func truncatePreview(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

// FrameWriter serializes framed JSON-RPC 2.0 messages safely across goroutines.
type FrameWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func NewFrameWriter(w io.Writer) *FrameWriter {
	return &FrameWriter{w: w}
}

func (fw *FrameWriter) WriteMessage(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(body) > MaxFrameBytes {
		return fmt.Errorf("%w: outgoing frame size %d exceeds 16 MiB cap", ErrFramingViolation, len(body))
	}
	header := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if _, err := io.WriteString(fw.w, header); err != nil {
		return err
	}
	_, err = fw.w.Write(body)
	return err
}

// --- Method Timeouts (04-plugin-api.md §2.3) ---

type methodTimeoutSpec struct {
	def time.Duration
	max time.Duration
}

func lookupMethodTimeout(method string, overrides map[string]time.Duration) time.Duration {
	spec := methodTimeoutSpec{def: 5 * time.Second, max: 15 * time.Second}
	switch {
	case method == "initialize":
		spec = methodTimeoutSpec{def: 5 * time.Second, max: 15 * time.Second}
	case method == "linter/check":
		spec = methodTimeoutSpec{def: 2 * time.Second, max: 5 * time.Second}
	case method == "redactor/redact":
		spec = methodTimeoutSpec{def: 5 * time.Second, max: 15 * time.Second}
	case method == "formatter/format":
		spec = methodTimeoutSpec{def: 5 * time.Second, max: 15 * time.Second}
	case strings.HasPrefix(method, "snippet/"), strings.HasPrefix(method, "guidePack/"):
		spec = methodTimeoutSpec{def: 5 * time.Second, max: 15 * time.Second}
	case method == "grader/grade":
		spec = methodTimeoutSpec{def: 60 * time.Second, max: 300 * time.Second}
	case method == "reviewer/review", method == "lens/analyse":
		spec = methodTimeoutSpec{def: 180 * time.Second, max: 600 * time.Second}
	case strings.HasPrefix(method, "storage/"):
		spec = methodTimeoutSpec{def: 120 * time.Second, max: 600 * time.Second}
	case method == "shutdown":
		spec = methodTimeoutSpec{def: 3 * time.Second, max: 3 * time.Second}
	}
	if overrides != nil {
		if d, ok := overrides[method]; ok && d > 0 {
			if d > spec.max {
				return spec.max
			}
			return d
		}
	}
	return spec.def
}

// --- Sliding-Window Reverse-RPC Rate Limiter (-32009, N-12) ---

type RateLimitConfig struct {
	MaxLogsPerWindow       int
	LogWindow              time.Duration
	MaxBlobReadsPerRequest int
	MaxLLMCallsPerRequest  int
}

func (c RateLimitConfig) withDefaults() RateLimitConfig {
	if c.MaxLogsPerWindow <= 0 {
		c.MaxLogsPerWindow = 100
	}
	if c.LogWindow <= 0 {
		c.LogWindow = 10 * time.Second
	}
	if c.MaxBlobReadsPerRequest <= 0 {
		c.MaxBlobReadsPerRequest = 200
	}
	if c.MaxLLMCallsPerRequest <= 0 {
		c.MaxLLMCallsPerRequest = 20
	}
	return c
}

type slidingWindowLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	events []time.Time
}

func newSlidingWindowLimiter(max int, window time.Duration) *slidingWindowLimiter {
	return &slidingWindowLimiter{max: max, window: window}
}

func (l *slidingWindowLimiter) Allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	keep := l.events[:0]
	for _, ts := range l.events {
		if ts.After(cutoff) {
			keep = append(keep, ts)
		}
	}
	l.events = keep
	if len(l.events) >= l.max {
		return false
	}
	l.events = append(l.events, now)
	return true
}
