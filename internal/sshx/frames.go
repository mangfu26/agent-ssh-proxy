package sshx

import (
	"bytes"
	"strconv"
	"strings"
	"sync"
)

// frameMagic is the byte sequence (RS control char + tag) that starts every
// protocol marker. It is chosen because it never appears in normal terminal
// output in practice, and the per-run random token makes collisions with
// command output practically impossible.
const frameMagic = "\x1eAGENTX "

// frameSentinel is printed by the remote shell immediately before a marker.
// It lets the parser separate command output from noise that a shell can put
// on the marker's line (for example an xtrace "+ " prefix): output is
// everything before the sentinel, while bytes between the sentinel's newline
// and the marker are discarded.
const frameSentinel = "\x1d\n"

// maxBuffered bounds how many bytes the parser holds back while looking for
// the start of a marker. Output without newlines is flushed as it arrives
// beyond this window, so a command that prints megabytes of binary data can
// never grow the parser's buffer without bound.
const maxBuffered = 32 << 10

// maxMarkerLine bounds a marker line that never terminates. Real markers are
// short; anything longer is treated as output/noise so a malicious or broken
// server cannot pin memory.
const maxMarkerLine = 64 << 10

type frameKind int

const (
	frameBegin frameKind = iota
	frameEnd
)

// frameEvent is emitted by the parser when a marker line is completed.
type frameEvent struct {
	kind frameKind
	rc   int    // valid for frameEnd
	pid  string // shell PID reported by the end marker, valid for frameEnd
	// shellPID is the value of the shell variable the startup handshake set to
	// its PID. A replaced shell loses it, while $$ can survive an exec with the
	// same process ID, so both are checked.
	shellPID string
}

// outputSink receives command output (already stripped of markers).
type outputSink interface {
	WriteOutput(p []byte) error
}

// frameParser separates command output from protocol marker lines. The parser
// is fed arbitrary chunks: marker lines may be split across reads and terminal
// escape sequences may appear before the marker on the same line, so markers
// are located by searching within a rolling buffer instead of by line prefix.
//
// Feed must be called from a single goroutine (the SSH output pump). SetToken
// and SetSink may be called from other goroutines.
type frameParser struct {
	mu      sync.Mutex
	token   string
	pending []byte
	begun   bool
	sink    outputSink
}

// SetToken arms the parser for a new command token and replaces the output
// sink. Output received before the BEGIN marker is discarded.
func (p *frameParser) SetToken(token string, sink outputSink) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.token = token
	p.sink = sink
	p.pending = p.pending[:0]
	p.begun = false
}

// Reset disarms the parser; all further output is discarded.
func (p *frameParser) Reset() {
	p.SetToken("", nil)
}

// Feed consumes a chunk of PTY output and returns completed events. Output is
// written to the current sink while a marker sequence is active.
func (p *frameParser) Feed(chunk []byte) []frameEvent {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token == "" {
		return nil
	}
	p.pending = append(p.pending, chunk...)
	prefix := []byte(frameMagic + p.token)
	var events []frameEvent
	for {
		i := bytes.Index(p.pending, prefix)
		if i < 0 {
			p.holdBuffer()
			return events
		}
		rest := p.pending[i:]
		nl := bytes.IndexByte(rest, '\n')
		if nl < 0 {
			// The marker line is not complete yet.
			if len(rest) > maxMarkerLine {
				// Not a marker line after all; drop the false prefix and keep
				// searching so buffering stays bounded.
				p.flushBeforeMarker(i, false)
				p.pending = append(p.pending[:0], p.pending[i+1:]...)
				continue
			}
			consumed := p.flushBeforeMarker(i, false)
			if consumed > 0 {
				p.pending = append(p.pending[:0], p.pending[consumed:]...)
			}
			// Pathological input (no newline at all): keep emitting the oldest
			// bytes so the buffer stays bounded.
			if len(p.pending) > maxBuffered+maxMarkerLine {
				drop := len(p.pending) - maxBuffered - maxMarkerLine
				p.emit(p.pending[:drop])
				p.pending = append(p.pending[:0], p.pending[drop:]...)
			}
			return events
		}

		// Copy the marker's tail before p.pending is mutated; line aliases
		// p.pending and would otherwise be overwritten by the copy below.
		line := rest[:nl]
		var tail string
		if len(line) > len(prefix) {
			tail = strings.TrimSpace(string(line[len(prefix):]))
		}
		p.flushBeforeMarker(i, true)
		p.pending = append(p.pending[:0], rest[nl+1:]...)

		switch {
		case tail == "BEGIN":
			p.begun = true
			events = append(events, frameEvent{kind: frameBegin})
		case strings.HasPrefix(tail, "END "):
			ev := p.parseEnd(tail)
			p.begun = false
			p.sink = nil
			events = append(events, ev)
		}
	}
}

// parseEnd decodes the fields of an end marker. Exit status -1 marks a
// malformed marker so the caller can report an unknown result.
func (p *frameParser) parseEnd(tail string) frameEvent {
	fields := strings.Fields(tail)
	ev := frameEvent{kind: frameEnd, rc: -1}
	if len(fields) >= 2 {
		if rc, err := strconv.Atoi(fields[1]); err == nil {
			ev.rc = rc
		}
	}
	if len(fields) >= 3 {
		ev.pid = fields[2]
	}
	if len(fields) >= 4 {
		ev.shellPID = fields[3]
	}
	return ev
}

// flushBeforeMarker emits the command output that precedes a marker at index
// i and reports how many leading bytes of p.pending were handled (they may
// then be dropped). The protocol sentinel ends the real output: bytes before
// it are command output, while the sentinel itself and everything between it
// and the marker are protocol noise (xtrace prefixes, prompts) and never reach
// the output. With markerComplete everything before the marker belongs to the
// framing line and is discarded after the output is emitted. Without a
// complete marker line only complete output lines can be emitted: an
// unterminated line before the marker may still turn out to be a prompt or
// xtrace prefix, so it is kept.
func (p *frameParser) flushBeforeMarker(i int, markerComplete bool) int {
	out := p.pending[:i]
	if !p.begun && !markerComplete {
		// Output before BEGIN is discarded entirely.
		return i
	}
	if s, _ := lastSentinel(out); s >= 0 {
		p.emit(out[:s])
		return i
	}
	if markerComplete {
		if k := bytes.LastIndexByte(out, '\n'); k >= 0 {
			p.emit(out[:k+1])
		}
		return i
	}
	if k := bytes.LastIndexByte(out, '\n'); k >= 0 {
		p.emit(out[:k+1])
		return k + 1
	}
	return 0
}

// holdBuffer handles a chunk with no complete marker: output before BEGIN is
// discarded, and complete lines after BEGIN are emitted immediately. The
// unterminated tail is kept so a split marker prefix is still recognised, but
// only up to maxBuffered bytes.
func (p *frameParser) holdBuffer() {
	if !p.begun {
		keep := len(frameMagic) + len(p.token) - 1
		if len(p.pending) > keep {
			p.pending = append(p.pending[:0], p.pending[len(p.pending)-keep:]...)
		}
		return
	}
	// A sentinel ends the real output, so everything after it is noise and
	// must not be emitted while the marker line is still on its way. Drop it,
	// keeping the sentinel and only the shortest possible split marker prefix
	// so a marker spread across reads is still recognised.
	if s, w := lastSentinel(p.pending); s >= 0 {
		p.emit(p.pending[:s])
		keep := len(frameMagic) + len(p.token) - 1
		rest := p.pending[s+w:]
		if len(rest) > keep {
			rest = rest[len(rest)-keep:]
		}
		p.pending = append(p.pending[:0], p.pending[s:s+w]...)
		p.pending = append(p.pending, rest...)
		return
	}
	if k := bytes.LastIndexByte(p.pending, '\n'); k >= 0 {
		end := k + 1
		// Never emit a protocol sentinel as output: its marker prefix may be
		// split across chunks and only arrive with the next read.
		if n := sentinelSuffixLen(p.pending[:end]); n > 0 {
			end -= n
		}
		if end > 0 {
			p.emit(p.pending[:end])
			p.pending = append(p.pending[:0], p.pending[end:]...)
		}
	}
	if len(p.pending) > maxBuffered {
		cut := len(p.pending) - maxBuffered
		p.emit(p.pending[:cut])
		p.pending = append(p.pending[:0], p.pending[cut:]...)
	}
}

// emit writes output bytes to the sink while a frame is active.
func (p *frameParser) emit(b []byte) {
	if len(b) == 0 || !p.begun || p.sink == nil {
		return
	}
	_ = p.sink.WriteOutput(b)
}

// lastSentinel reports the start index and length of the last protocol
// sentinel in b, or -1 when b has none. The remote PTY may translate the
// sentinel's newline to CRLF, so both forms are recognised.
func lastSentinel(b []byte) (start, width int) {
	start = -1
	if i := bytes.LastIndex(b, []byte{0x1d, '\n'}); i >= 0 {
		start, width = i, 2
	}
	if i := bytes.LastIndex(b, []byte{0x1d, '\r', '\n'}); i > start {
		start, width = i, 3
	}
	return start, width
}

// sentinelSuffixLen reports the length of a protocol sentinel at the end of b.
// The remote PTY may translate the sentinel's newline to CRLF.
func sentinelSuffixLen(b []byte) int {
	n := len(b)
	if n >= 2 && b[n-2] == 0x1d && b[n-1] == '\n' {
		return 2
	}
	if n >= 3 && b[n-3] == 0x1d && b[n-2] == '\r' && b[n-1] == '\n' {
		return 3
	}
	return 0
}

// shellQuote quotes s for POSIX shells using single quotes. It is used to pass
// the requested command to eval inside the persistent shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
