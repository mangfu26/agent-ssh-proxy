package sshx

import (
	"bytes"
	"testing"
)

type collector struct{ bytes.Buffer }

func (c *collector) WriteOutput(p []byte) error {
	c.Buffer.Write(p)
	return nil
}

func feedInChunks(p *frameParser, stream []byte, size int) []frameEvent {
	var events []frameEvent
	for i := 0; i < len(stream); i += size {
		end := i + size
		if end > len(stream) {
			end = len(stream)
		}
		events = append(events, p.Feed(stream[i:end])...)
	}
	return events
}

func TestFrameParserAcrossChunkBoundaries(t *testing.T) {
	const token = "0123456789abcdef"
	const payload = "line one\nline two 中文\n"
	begin := "\x1eAGENTX " + token + " BEGIN\n"
	end := "\x1eAGENTX " + token + " END 3 4242\n"
	stream := []byte(begin + payload + end)

	for _, size := range []int{1, 2, 3, 5, 7, 16, 64, len(stream)} {
		var sink collector
		var p frameParser
		p.SetToken(token, &sink)
		events := feedInChunks(&p, stream, size)

		if got := sink.String(); got != payload {
			t.Fatalf("chunk size %d: output = %q, want %q", size, got, payload)
		}
		if len(events) != 2 {
			t.Fatalf("chunk size %d: events = %+v, want begin+end", size, events)
		}
		if events[0].kind != frameBegin {
			t.Fatalf("chunk size %d: first event = %+v", size, events[0])
		}
		if events[1].kind != frameEnd || events[1].rc != 3 || events[1].pid != "4242" {
			t.Fatalf("chunk size %d: end event = %+v", size, events[1])
		}
	}
}

func TestFrameParserIgnoresOutputOutsideFrame(t *testing.T) {
	const token = "feedface"
	begin := "\x1eAGENTX " + token + " BEGIN\n"
	end := "\x1eAGENTX " + token + " END 0 100\n"

	var sink collector
	var p frameParser
	p.SetToken(token, &sink)

	events := p.Feed([]byte("shell banner\nprompt$ "))
	if len(events) != 0 || sink.Len() != 0 {
		t.Fatalf("pre-frame output leaked: events=%v output=%q", events, sink.String())
	}
	p.Feed([]byte(begin))
	p.Feed([]byte("kept\n"))
	p.Feed([]byte(end))
	p.Feed([]byte("trailing prompt\n"))
	if got := sink.String(); got != "kept\n" {
		t.Fatalf("output = %q, want %q", got, "kept\n")
	}
}

func TestFrameParserToleratesLinePrefixesAndCR(t *testing.T) {
	const token = "cafe"
	stream := []byte("+ \x1eAGENTX " + token + " BEGIN\r\n" +
		"visible\r\n" +
		"+ \x1eAGENTX " + token + " END 0 77\r\n")

	var sink collector
	var p frameParser
	p.SetToken(token, &sink)
	events := feedInChunks(&p, stream, 4)

	if len(events) != 2 {
		t.Fatalf("events = %+v", events)
	}
	if events[1].kind != frameEnd || events[1].rc != 0 || events[1].pid != "77" {
		t.Fatalf("end event = %+v", events[1])
	}
	if got := sink.String(); got != "visible\r\n" {
		t.Fatalf("output = %q, want %q", got, "visible\r\n")
	}
}

func TestFrameParserKeepsMarkerLikeTextWithoutToken(t *testing.T) {
	const token = "abcd"
	var sink collector
	var p frameParser
	p.SetToken(token, &sink)
	p.Feed([]byte("\x1eAGENTX " + token + " BEGIN\n"))
	p.Feed([]byte("not a marker: \x1eAGENTX other BEGIN\n"))
	p.Feed([]byte("plain 中文 output\n"))
	p.Feed([]byte("\x1eAGENTX " + token + " END 0 5\n"))
	if got, want := sink.String(), "not a marker: \x1eAGENTX other BEGIN\nplain 中文 output\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestFrameParserMalformedEndReportsNoStatus(t *testing.T) {
	const token = "beef"
	var sink collector
	var p frameParser
	p.SetToken(token, &sink)
	p.Feed([]byte("\x1eAGENTX " + token + " END bogus 9\n"))
	if len(p.pending) != 0 {
		t.Fatalf("malformed end was not consumed: %q", p.pending)
	}
	// A malformed END must still terminate the frame; a following Feed with no
	// data reports nothing new.
	events := p.Feed(nil)
	if len(events) != 0 {
		t.Fatalf("events after malformed end = %+v, want none", events)
	}

	// The event itself is reported by the Feed that completes the line.
	var sink2 collector
	var p2 frameParser
	p2.SetToken(token, &sink2)
	events = p2.Feed([]byte("\x1eAGENTX " + token + " END bogus 9\n"))
	if len(events) != 1 || events[0].kind != frameEnd || events[0].rc != -1 {
		t.Fatalf("events = %+v, want one frameEnd with rc=-1", events)
	}
}

func TestFrameParserStripsSentinelAndChecksShellIdentity(t *testing.T) {
	const token = "0123456789abcdef"
	begin := "\x1d\n\x1eAGENTX " + token + " BEGIN\n"
	end := "\x1d\n\x1eAGENTX " + token + " END 0 4242 4242\n"
	payload := "output without trailing newline"
	stream := []byte(begin + payload + end)

	for _, size := range []int{1, 2, 3, 5, 7, 16, 64, len(stream)} {
		var sink collector
		var p frameParser
		p.SetToken(token, &sink)
		events := feedInChunks(&p, stream, size)
		if got := sink.String(); got != payload {
			t.Fatalf("chunk size %d: output = %q, want %q", size, got, payload)
		}
		if len(events) != 2 || events[1].kind != frameEnd {
			t.Fatalf("chunk size %d: events = %+v", size, events)
		}
		if events[1].pid != "4242" || events[1].shellPID != "4242" {
			t.Fatalf("chunk size %d: end identity = %+v", size, events[1])
		}
	}
}

func TestFrameParserStripsSentinelBeforeNoise(t *testing.T) {
	const token = "0123456789abcdef"
	begin := "\x1d\n\x1eAGENTX " + token + " BEGIN\n"
	end := "\x1eAGENTX " + token + " END 0 4242 4242\n"
	const payload = "line one\nline two"

	cases := map[string]string{
		"lf noise":                 "\x1d\n+ ",
		"crlf noise":               "\x1d\r\n+ ",
		"lf noise with newlines":   "\x1d\n+ printf '\x1eAGENTX' ...\n+ xtrace noise\n",
		"crlf noise with newlines": "\x1d\r\n+ trace one\r\n+ trace two\r\n",
	}
	for name, noise := range cases {
		stream := []byte(begin + payload + noise + end)
		for _, size := range []int{1, 2, 3, 5, 7, 16, 64, len(stream)} {
			var sink collector
			var p frameParser
			p.SetToken(token, &sink)
			events := feedInChunks(&p, stream, size)
			if got := sink.String(); got != payload {
				t.Fatalf("%s, chunk size %d: output = %q, want %q", name, size, got, payload)
			}
			if len(events) != 2 || events[1].kind != frameEnd || events[1].rc != 0 || events[1].pid != "4242" {
				t.Fatalf("%s, chunk size %d: events = %+v", name, size, events)
			}
			if len(p.pending) != 0 {
				t.Fatalf("%s, chunk size %d: parser retained %q", name, size, p.pending)
			}
		}
	}
}

func TestFrameParserWithoutSentinelKeepsOnlyCompleteLines(t *testing.T) {
	const token = "beef"
	begin := "\x1eAGENTX " + token + " BEGIN\n"
	end := "\x1eAGENTX " + token + " END 0 11 11\n"
	const payload = "visible\n"

	// Without a sentinel the parser has no way to tell output from a prompt or
	// xtrace prefix on the marker's line, so only complete lines are output.
	stream := []byte(begin + payload + "+ partial" + end)
	for _, size := range []int{1, 2, 3, 7, len(stream)} {
		var sink collector
		var p frameParser
		p.SetToken(token, &sink)
		events := feedInChunks(&p, stream, size)
		if got := sink.String(); got != payload {
			t.Fatalf("chunk size %d: output = %q, want %q", size, got, payload)
		}
		if len(events) != 2 || events[1].kind != frameEnd {
			t.Fatalf("chunk size %d: events = %+v", size, events)
		}
	}
}

func TestFrameParserFlushesUnterminatedOutput(t *testing.T) {
	const token = "cafe"
	var sink collector
	var p frameParser
	p.SetToken(token, &sink)
	p.Feed([]byte("\x1eAGENTX " + token + " BEGIN\n"))

	// Feed much more data than the parser may hold back, without newlines.
	total := maxBuffered*3 + 123
	chunk := bytes.Repeat([]byte("a"), 4096)
	for written := 0; written < total; written += len(chunk) {
		n := len(chunk)
		if written+n > total {
			n = total - written
		}
		p.Feed(chunk[:n])
	}
	if sink.Len() == 0 {
		t.Fatalf("long unterminated output was not flushed")
	}
	if len(p.pending) > maxBuffered+len(chunk) {
		t.Fatalf("parser retained %d bytes, want bounded buffering", len(p.pending))
	}

	// The sentinel terminates the line; the remaining buffered bytes must be
	// emitted and the total output must be exact.
	p.Feed([]byte("\x1d\n\x1eAGENTX " + token + " END 0 9 9\n"))
	if sink.Len() != total {
		t.Fatalf("output length = %d, want %d", sink.Len(), total)
	}
	if got := sink.Bytes(); len(got) != total || got[0] != 'a' || got[total-1] != 'a' {
		t.Fatalf("output corrupted (length %d)", len(got))
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"echo hi":             "'echo hi'",
		"echo 'hi'":           `'echo '\''hi'\'''`,
		`echo "a" && cd /tmp`: `'echo "a" && cd /tmp'`,
		"line1\nline2":        "'line1\nline2'",
		"$HOME `id`":          "'$HOME `id`'",
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Fatalf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}
