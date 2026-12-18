package sshx

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"agent-ssh-proxy/internal/core"
	"agent-ssh-proxy/internal/events"
)

func eventTypes(evs []events.Event) []string {
	out := make([]string, 0, len(evs))
	for _, ev := range evs {
		out = append(out, fmt.Sprintf("%s#%d", ev.Type, ev.Seq))
	}
	return out
}

func collectUntil(t *testing.T, sub *events.Subscription, timeout time.Duration, done func([]events.Event) bool) []events.Event {
	t.Helper()
	var all []events.Event
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		evs, lagged, lagSeq, closed := sub.Poll()
		if lagged {
			t.Fatalf("subscriber lagged at seq %d", lagSeq)
		}
		all = append(all, evs...)
		if done(all) {
			return all
		}
		if closed {
			t.Fatalf("subscription closed while waiting for events; got %v", eventTypes(all))
		}
		select {
		case <-sub.Wake():
		case <-deadline.C:
			t.Fatalf("timed out waiting for events; got %v", eventTypes(all))
		}
	}
}

func decodePayload[T any](t *testing.T, ev events.Event) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(ev.Data, &v); err != nil {
		t.Fatalf("decode %s payload: %v (%s)", ev.Type, err, ev.Data)
	}
	return v
}

func checkIncreasingSeq(t *testing.T, evs []events.Event) {
	t.Helper()
	var prev uint64
	for i, ev := range evs {
		if ev.Seq <= prev {
			t.Fatalf("event %d (%s) seq %d is not after previous %d: %v", i, ev.Type, ev.Seq, prev, eventTypes(evs))
		}
		prev = ev.Seq
	}
}

func hasTaskUpdated(evs []events.Event, taskID, status string) bool {
	for _, ev := range evs {
		if ev.Type != events.TypeTaskUpdated {
			continue
		}
		var task core.Task
		if json.Unmarshal(ev.Data, &task) == nil && task.ID == taskID && task.Status == status {
			return true
		}
	}
	return false
}

func hasTerminalStatus(evs []events.Event, termID, status string) bool {
	for _, ev := range evs {
		if ev.Type != events.TypeTerminalUpdated {
			continue
		}
		var term core.Terminal
		if json.Unmarshal(ev.Data, &term) == nil && term.ID == termID && term.Status == status {
			return true
		}
	}
	return false
}

func hasEventForID(evs []events.Event, typ, id string) bool {
	for _, ev := range evs {
		if ev.Type != typ {
			continue
		}
		var p events.IDPayload
		if json.Unmarshal(ev.Data, &p) == nil && p.ID == id {
			return true
		}
	}
	return false
}

func TestManagerPublishesTerminalTaskOutputAndAuditEvents(t *testing.T) {
	hub := events.NewHub(256)
	env := newTestEnv(t, func(o *Options) { o.Events = hub })
	env.st.SetEventHub(hub)
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	task := env.run("echo hello-event")

	all := collectUntil(t, sub, 15*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, task.ID, core.TaskSucceeded) && hasTerminalStatus(evs, env.term.ID, core.TerminalIdle)
	})
	checkIncreasingSeq(t, all)

	var (
		terminalCreated int
		taskCreated     int
		taskOutputs     []events.TaskOutputPayload
		auditTypes      []string
	)
	for _, ev := range all {
		if strings.Contains(string(ev.Data), "s3cret") {
			t.Fatalf("%s event leaked the credential secret: %s", ev.Type, ev.Data)
		}
		switch ev.Type {
		case events.TypeTerminalCreated:
			terminalCreated++
			term := decodePayload[core.Terminal](t, ev)
			if term.ID != env.term.ID || term.Status != core.TerminalIdle || term.CreatedAt == "" {
				t.Fatalf("terminal.created payload = %+v", term)
			}
			if term.CurrentTaskID != nil {
				t.Fatalf("terminal.created has current_task_id %q", *term.CurrentTaskID)
			}
		case events.TypeTaskCreated:
			taskCreated++
			createdTask := decodePayload[core.Task](t, ev)
			if createdTask.ID != task.ID || createdTask.Status != core.TaskQueued || createdTask.Command != "echo hello-event" {
				t.Fatalf("task.created payload = %+v", createdTask)
			}
		case events.TypeTaskOutput:
			p := decodePayload[events.TaskOutputPayload](t, ev)
			if p.TaskID == task.ID {
				taskOutputs = append(taskOutputs, p)
			}
		case events.TypeAuditCreated:
			entry := decodePayload[core.AuditEntry](t, ev)
			auditTypes = append(auditTypes, entry.Type)
		}
	}
	if terminalCreated != 1 {
		t.Fatalf("terminal.created events = %d, want 1", terminalCreated)
	}
	if taskCreated != 1 {
		t.Fatalf("task.created events = %d, want 1", taskCreated)
	}

	// The host key trust changed through TestProfile, so host.updated carries
	// the pinned fingerprint.
	var hostUpdated bool
	for _, ev := range all {
		if ev.Type != events.TypeHostUpdated {
			continue
		}
		host := decodePayload[core.Host](t, ev)
		if host.ID == env.host.ID && host.HostKey == env.srv.Fingerprint() {
			hostUpdated = true
		}
	}
	if !hostUpdated {
		t.Fatalf("missing host.updated with trusted fingerprint: %v", eventTypes(all))
	}

	var runningTask, finishedTask *core.Task
	for _, ev := range all {
		if ev.Type != events.TypeTaskUpdated {
			continue
		}
		got := decodePayload[core.Task](t, ev)
		if got.ID != task.ID {
			continue
		}
		switch got.Status {
		case core.TaskRunning:
			copyTask := got
			runningTask = &copyTask
		case core.TaskSucceeded:
			copyTask := got
			finishedTask = &copyTask
		}
	}
	if runningTask == nil || runningTask.StartedAt == nil {
		t.Fatalf("missing task.updated running with started_at: %v", eventTypes(all))
	}
	if finishedTask == nil || finishedTask.FinishedAt == nil || finishedTask.ExitCode == nil || *finishedTask.ExitCode != 0 {
		t.Fatalf("task.updated succeeded payload = %+v", finishedTask)
	}

	var termRunning, termIdle *core.Terminal
	for _, ev := range all {
		if ev.Type != events.TypeTerminalUpdated {
			continue
		}
		term := decodePayload[core.Terminal](t, ev)
		if term.ID != env.term.ID {
			continue
		}
		switch term.Status {
		case core.TerminalRunning:
			c := term
			termRunning = &c
		case core.TerminalIdle:
			c := term
			termIdle = &c
		}
	}
	if termRunning == nil || termRunning.CurrentTaskID == nil || *termRunning.CurrentTaskID != task.ID {
		t.Fatalf("terminal.updated running payload = %+v: %v", termRunning, eventTypes(all))
	}
	if termIdle == nil || termIdle.CurrentTaskID != nil {
		t.Fatalf("terminal.updated idle payload = %+v", termIdle)
	}

	if len(taskOutputs) == 0 {
		t.Fatalf("no task.output events: %v", eventTypes(all))
	}
	var outText strings.Builder
	next := int64(0)
	for _, p := range taskOutputs {
		if p.Offset != next || p.NextOffset != p.Offset+int64(len(p.Data)) {
			t.Fatalf("task.output offsets = %d/%d after %d", p.Offset, p.NextOffset, next)
		}
		next = p.NextOffset
		outText.WriteString(p.Data)
	}
	if !strings.Contains(outText.String(), "hello-event") {
		t.Fatalf("task.output data = %q", outText.String())
	}

	seen := map[string]bool{}
	for _, typ := range auditTypes {
		seen[typ] = true
	}
	for _, want := range []string{"host.trusted", "terminal.opened", "task.started", "task.succeeded"} {
		if !seen[want] {
			t.Fatalf("audit.created missing %q: %v", want, auditTypes)
		}
	}
}

func TestTaskRejectedAndFailedEvents(t *testing.T) {
	hub := events.NewHub(128)
	env := newTestEnv(t, func(o *Options) {
		o.Policy = denyAllPolicy{}
		o.Events = hub
	})
	env.st.SetEventHub(hub)
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	task := env.run("rm -rf /")
	if task.Status != core.TaskRejected {
		t.Fatalf("denied task status = %q", task.Status)
	}
	all := collectUntil(t, sub, 10*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, task.ID, core.TaskRejected) && hasAuditType(evs, "task.rejected")
	})
	checkIncreasingSeq(t, all)
	var created bool
	var rejected *core.Task
	for _, ev := range all {
		switch ev.Type {
		case events.TypeTaskCreated:
			got := decodePayload[core.Task](t, ev)
			if got.ID == task.ID && got.Status == core.TaskQueued {
				created = true
			}
		case events.TypeTaskUpdated:
			got := decodePayload[core.Task](t, ev)
			if got.ID == task.ID && got.Status == core.TaskRejected {
				c := got
				rejected = &c
			}
		}
	}
	if !created {
		t.Fatalf("missing task.created queued before rejection: %v", eventTypes(all))
	}
	if rejected == nil || rejected.Error == nil || !strings.Contains(*rejected.Error, "denied by the test policy") {
		t.Fatalf("task.updated rejected payload = %+v", rejected)
	}
	if hasTerminalStatus(all, env.term.ID, core.TerminalRunning) {
		t.Fatalf("rejected task changed terminal to running: %v", eventTypes(all))
	}

	// A non-zero exit code publishes task.updated failed with the exit code.
	hub2 := events.NewHub(128)
	env2 := newTestEnv(t, func(o *Options) { o.Events = hub2 })
	env2.st.SetEventHub(hub2)
	sub2, _, _, _ := hub2.Subscribe(nil)
	defer sub2.Close()
	env2.trust()
	env2.open()
	failedTask := env2.run("false")
	all2 := collectUntil(t, sub2, 15*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, failedTask.ID, core.TaskFailed) && hasAuditType(evs, "task.failed")
	})
	checkIncreasingSeq(t, all2)
	var failed *core.Task
	for _, ev := range all2 {
		if ev.Type != events.TypeTaskUpdated {
			continue
		}
		got := decodePayload[core.Task](t, ev)
		if got.ID == failedTask.ID && got.Status == core.TaskFailed {
			c := got
			failed = &c
		}
	}
	if failed == nil || failed.ExitCode == nil || *failed.ExitCode != 1 {
		t.Fatalf("task.updated failed payload = %+v", failed)
	}
}

func TestIdempotentTaskReplayPublishesNoEvents(t *testing.T) {
	hub := events.NewHub(128)
	env := newTestEnv(t, func(o *Options) { o.Events = hub })
	env.st.SetEventHub(hub)
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	req := StartTaskRequest{
		TerminalID: env.term.ID,
		Command:    "echo once",
		Purpose:    "test",
		ActorID:    "tester",
		RequestID:  "req-once",
	}
	task, replayed, err := env.mgr.StartTask(context.Background(), req)
	if err != nil || replayed {
		t.Fatalf("first StartTask: task=%v replayed=%v err=%v", task, replayed, err)
	}
	all := collectUntil(t, sub, 15*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, task.ID, core.TaskSucceeded) && hasTerminalStatus(evs, env.term.ID, core.TerminalIdle)
	})
	checkIncreasingSeq(t, all)
	lastSeq := all[len(all)-1].Seq

	again, replayed, err := env.mgr.StartTask(context.Background(), req)
	if err != nil || !replayed || again.ID != task.ID {
		t.Fatalf("replayed StartTask: task=%v replayed=%v err=%v", again, replayed, err)
	}
	sentinel := hub.Publish("test.sentinel", nil)
	if sentinel.Seq != lastSeq+1 {
		t.Fatalf("idempotent replay published %d unexpected event(s)", sentinel.Seq-lastSeq-1)
	}
}

func TestTaskOutputEventsAreContiguousAndSplit(t *testing.T) {
	hub := events.NewHub(512)
	env := newTestEnv(t, func(o *Options) { o.Events = hub })
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	task := env.run(`i=0; while [ $i -lt 4000 ]; do printf '中a测试\n'; i=$((i+1)); done`)

	all := collectUntil(t, sub, 30*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, task.ID, core.TaskSucceeded)
	})
	checkIncreasingSeq(t, all)

	var outputs []events.TaskOutputPayload
	for _, ev := range all {
		if ev.Type != events.TypeTaskOutput {
			continue
		}
		p := decodePayload[events.TaskOutputPayload](t, ev)
		if p.TaskID == task.ID {
			outputs = append(outputs, p)
		}
	}
	if len(outputs) < 2 {
		t.Fatalf("expected output to be split across events beyond %d bytes, got %d events", maxOutputEventBytes, len(outputs))
	}
	var text strings.Builder
	var next int64
	for i, p := range outputs {
		if p.Offset != next {
			t.Fatalf("output event %d offset = %d, want %d", i, p.Offset, next)
		}
		if !utf8.ValidString(p.Data) {
			t.Fatalf("output event %d contains invalid UTF-8", i)
		}
		if p.Data == "" || len(p.Data) > maxOutputEventBytes {
			t.Fatalf("output event %d data length = %d", i, len(p.Data))
		}
		if p.NextOffset != p.Offset+int64(len(p.Data)) {
			t.Fatalf("output event %d next_offset = %d, offset = %d, len = %d", i, p.NextOffset, p.Offset, len(p.Data))
		}
		next = p.NextOffset
		text.WriteString(p.Data)
	}
	stored, err := env.st.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	fileBytes, err := os.ReadFile(stored.OutputPath)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	if text.String() != string(fileBytes) {
		t.Fatalf("concatenated events (%d bytes) differ from output file (%d bytes)", text.Len(), len(fileBytes))
	}
	if next != int64(len(fileBytes)) {
		t.Fatalf("final next_offset = %d, file size = %d", next, len(fileBytes))
	}
}

func TestTaskOutputEventsStopAtLimit(t *testing.T) {
	hub := events.NewHub(256)
	env := newTestEnv(t, func(o *Options) {
		o.Events = hub
		o.OutputLimit = 64
	})
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	task := env.run(`i=0; while [ $i -lt 100 ]; do printf '0123456789'; i=$((i+1)); done`)

	all := collectUntil(t, sub, 20*time.Second, func(evs []events.Event) bool {
		return hasTaskUpdated(evs, task.ID, core.TaskSucceeded)
	})
	checkIncreasingSeq(t, all)

	var outputs []events.TaskOutputPayload
	var finished core.Task
	for _, ev := range all {
		switch ev.Type {
		case events.TypeTaskOutput:
			p := decodePayload[events.TaskOutputPayload](t, ev)
			if p.TaskID == task.ID {
				outputs = append(outputs, p)
			}
		case events.TypeTaskUpdated:
			got := decodePayload[core.Task](t, ev)
			if got.ID == task.ID && got.Status == core.TaskSucceeded {
				finished = got
			}
		}
	}
	if !finished.Truncated {
		t.Fatalf("task.updated succeeded output_truncated = false, want true")
	}
	var text strings.Builder
	var next int64
	for i, p := range outputs {
		if p.Offset != next {
			t.Fatalf("output event %d offset = %d, want %d", i, p.Offset, next)
		}
		if p.NextOffset > 64 {
			t.Fatalf("output event %d next_offset = %d exceeds the limit 64", i, p.NextOffset)
		}
		if p.NextOffset != p.Offset+int64(len(p.Data)) {
			t.Fatalf("output event %d inconsistent offsets", i)
		}
		next = p.NextOffset
		text.WriteString(p.Data)
	}
	stored, err := env.st.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	fileBytes, err := os.ReadFile(stored.OutputPath)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	if len(fileBytes) != 64 {
		t.Fatalf("output file size = %d, want 64", len(fileBytes))
	}
	if text.String() != string(fileBytes) || next != 64 {
		t.Fatalf("events (%d bytes, next %d) differ from file (%d bytes)", text.Len(), next, len(fileBytes))
	}
}

func TestTaskExecOutputEventsFlushUTF8Boundary(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "out.log"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ch := make(chan events.TaskOutputPayload, 16)
	ex := newTaskExec("task_1", "tok", f, 0, func(p events.TaskOutputPayload) { ch <- p })
	defer ex.close()

	if err := ex.WriteOutput([]byte("hello")); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	select {
	case p := <-ch:
		if p.TaskID != "task_1" || p.Offset != 0 || p.NextOffset != 5 || p.Data != "hello" {
			t.Fatalf("first output event = %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("periodic flush did not emit buffered output")
	}

	// The first two bytes of "中" must be held back until the rune completes.
	if err := ex.WriteOutput([]byte{0xE4, 0xB8}); err != nil {
		t.Fatalf("write partial rune: %v", err)
	}
	select {
	case p := <-ch:
		t.Fatalf("partial UTF-8 rune was emitted early: %+v", p)
	case <-time.After(150 * time.Millisecond):
	}
	if err := ex.WriteOutput([]byte{0xAD}); err != nil {
		t.Fatalf("write final rune byte: %v", err)
	}
	select {
	case p := <-ch:
		if p.Offset != 5 || p.NextOffset != 8 || p.Data != "中" || !utf8.ValidString(p.Data) {
			t.Fatalf("completed rune event = %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("completed rune was not emitted")
	}

	if err := ex.WriteOutput([]byte("tail")); err != nil {
		t.Fatalf("write tail: %v", err)
	}
	ex.close()
	select {
	case p := <-ch:
		if p.Offset != 8 || p.NextOffset != 12 || p.Data != "tail" {
			t.Fatalf("final output event = %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("final flush did not emit remaining output")
	}
}

func TestTerminalEventsForDisconnectAndClose(t *testing.T) {
	hub := events.NewHub(128)
	env := newTestEnv(t, func(o *Options) { o.Events = hub })
	env.st.SetEventHub(hub)
	sub, _, _, _ := hub.Subscribe(nil)
	defer sub.Close()

	env.trust()
	env.open()
	collectUntil(t, sub, 10*time.Second, func(evs []events.Event) bool {
		for _, ev := range evs {
			if ev.Type != events.TypeTerminalCreated {
				continue
			}
			term := decodePayload[core.Terminal](t, ev)
			if term.ID == env.term.ID {
				return true
			}
		}
		return false
	})

	live := env.mgr.lookup(env.term.ID)
	if live == nil {
		t.Fatalf("live terminal not found")
	}
	live.forceClose()
	all := collectUntil(t, sub, 10*time.Second, func(evs []events.Event) bool {
		return hasTerminalStatus(evs, env.term.ID, core.TerminalDisconnected) && hasAuditType(evs, "terminal.disconnected")
	})
	checkIncreasingSeq(t, all)
	var disconnected *core.Terminal
	for _, ev := range all {
		if ev.Type != events.TypeTerminalUpdated {
			continue
		}
		term := decodePayload[core.Terminal](t, ev)
		if term.ID == env.term.ID && term.Status == core.TerminalDisconnected {
			c := term
			disconnected = &c
		}
	}
	if disconnected == nil || disconnected.LastError == "" {
		t.Fatalf("terminal.updated disconnected payload = %+v", disconnected)
	}
	if !hasAuditType(all, "terminal.disconnected") {
		t.Fatalf("missing audit.created terminal.disconnected: %v", eventTypes(all))
	}

	env.open()
	closedID := env.term.ID
	collectUntil(t, sub, 10*time.Second, func(evs []events.Event) bool {
		for _, ev := range evs {
			if ev.Type != events.TypeTerminalCreated {
				continue
			}
			term := decodePayload[core.Terminal](t, ev)
			if term.ID == closedID {
				return true
			}
		}
		return false
	})
	if err := env.mgr.CloseTerminal(context.Background(), closedID, "tester"); err != nil {
		t.Fatalf("close terminal: %v", err)
	}
	last := collectUntil(t, sub, 10*time.Second, func(evs []events.Event) bool {
		return hasEventForID(evs, events.TypeTerminalDeleted, closedID) && hasAuditType(evs, "terminal.closed")
	})
	checkIncreasingSeq(t, last)
	if !hasEventForID(last, events.TypeTerminalDeleted, closedID) {
		t.Fatalf("missing terminal.deleted for %s: %v", closedID, eventTypes(last))
	}
	if !hasAuditType(last, "terminal.closed") {
		t.Fatalf("missing audit.created terminal.closed: %v", eventTypes(last))
	}
}

func hasAuditType(evs []events.Event, typ string) bool {
	for _, ev := range evs {
		if ev.Type != events.TypeAuditCreated {
			continue
		}
		var entry core.AuditEntry
		if json.Unmarshal(ev.Data, &entry) == nil && entry.Type == typ {
			return true
		}
	}
	return false
}
