// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package writer

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

func newTestFileWriter(t *testing.T, maxLoggers, idleTimeoutMs int) (*FileWriter, *bytes.Buffer) {
	t.Helper()
	cfg := &config.Config{
		SyslogLogDir:       t.TempDir(),
		SyslogMaxLoggers:   maxLoggers,
		SyslogLoggerIdleTO: idleTimeoutMs,
	}
	var out bytes.Buffer
	var mu sync.Mutex
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(lockedWriter{&out, &mu}, nil))}
	fw := New(cfg, log)
	if err := fw.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { fw.Stop() })
	return fw, &out
}

type lockedWriter struct {
	w  io.Writer
	mu *sync.Mutex
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestSanitizeName(t *testing.T) {
	cases := map[string]string{
		"host-1.example.com": "host-1.example.com",
		"../../etc/passwd":   ".._.._etc_passwd",
		"a b/c\\d:e":         "a_b_c_d_e",
		"":                   "unknown",
		"Umlaut-ä":           "Umlaut-_",
	}
	for in, want := range cases {
		if got := SanitizeName(in); got != want {
			t.Errorf("SanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteMessageStaysInsideLogDir(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	if err := fw.WriteMessage("../escape", "line"); err != nil {
		t.Fatal(err)
	}
	fw.Flush()

	if _, err := os.Stat(filepath.Join(filepath.Dir(fw.logDir), "escape.log")); err == nil {
		t.Fatal("log file was written outside the log directory")
	}
	if got := readFile(t, filepath.Join(fw.logDir, ".._escape.log")); got != "line\n" {
		t.Fatalf("unexpected content %q", got)
	}
}

func TestOverflowWhenLoggerLimitReached(t *testing.T) {
	fw, out := newTestFileWriter(t, 2, 0)

	for i := 1; i <= 4; i++ {
		host := fmt.Sprintf("host%d", i)
		if err := fw.WriteMessage(host, "msg from "+host); err != nil {
			t.Fatal(err)
		}
	}
	fw.Flush()

	for _, host := range []string{"host1", "host2"} {
		if _, err := os.Stat(filepath.Join(fw.logDir, host+".log")); err != nil {
			t.Errorf("%s.log missing: %v", host, err)
		}
	}
	for _, host := range []string{"host3", "host4"} {
		if _, err := os.Stat(filepath.Join(fw.logDir, host+".log")); err == nil {
			t.Errorf("%s.log must not exist above the limit", host)
		}
	}
	overflow := readFile(t, filepath.Join(fw.logDir, OverflowLoggerName+".log"))
	if overflow != "msg from host3\nmsg from host4\n" {
		t.Fatalf("unexpected overflow content %q", overflow)
	}

	status := fw.Status()
	if status.Active != 2 || status.Max != 2 || status.OverflowMessages != 2 || status.LastOverflowAt == nil {
		t.Fatalf("unexpected status %+v", status)
	}

	// Only one warning within the warning interval
	if n := strings.Count(out.String(), "Logger limit reached"); n != 1 {
		t.Fatalf("expected 1 warning, got %d:\n%s", n, out.String())
	}

	// Hosts that already have a logger keep writing to their own file
	fw.WriteMessage("host1", "again")
	fw.Flush()
	if got := readFile(t, filepath.Join(fw.logDir, "host1.log")); got != "msg from host1\nagain\n" {
		t.Fatalf("unexpected host1 content %q", got)
	}
}

func TestIdleLoggerIsReleasedAndReopened(t *testing.T) {
	// One hour idle timeout; the test moves the clock with releaseIdleLoggers
	// instead of sleeping, so it does not depend on the speed of the machine
	fw, out := newTestFileWriter(t, 1, 3600000)
	later := func() time.Time { return time.Now().Add(2 * time.Hour) }

	fw.WriteMessage("idlehost", "first")
	fw.Flush()
	if fw.Status().Active != 1 {
		t.Fatal("logger should be active after the first message")
	}

	if released := fw.releaseIdleLoggers(later()); released != 1 {
		t.Fatalf("released %d loggers, want 1", released)
	}
	status := fw.Status()
	if status.Active != 0 || status.Released != 1 {
		t.Fatalf("idle logger not released: %+v", status)
	}
	if !strings.Contains(out.String(), "Released 1 idle loggers") {
		t.Fatalf("missing release log:\n%s", out.String())
	}

	// The released slot is free again: the next host gets its own file, not
	// _overflow.log, and the old file is reopened and appended to.
	fw.WriteMessage("otherhost", "other")
	fw.Flush()
	if _, err := os.Stat(filepath.Join(fw.logDir, OverflowLoggerName+".log")); err == nil {
		t.Fatal("released logger must free its slot")
	}
	fw.releaseIdleLoggers(later())
	fw.WriteMessage("idlehost", "second")
	fw.Flush()
	if got := readFile(t, filepath.Join(fw.logDir, "idlehost.log")); got != "first\nsecond\n" {
		t.Fatalf("unexpected content after reopen %q", got)
	}
}

func TestIdleTimeoutZeroNeverReleases(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	fw.WriteMessage("host", "line")
	fw.Flush()
	if released := fw.releaseIdleLoggers(time.Now().Add(24 * time.Hour)); released != 0 {
		t.Fatalf("released %d loggers with SYSLOG_LOGGER_IDLE_TIMEOUT=0", released)
	}
}

func TestLoggerWithBufferedLinesIsNotReleased(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 1)
	fw.WriteMessage("busy", "pending line")
	// No flush: the line is still buffered
	if released := fw.releaseIdleLoggers(time.Now().Add(time.Hour)); released != 0 {
		t.Fatal("logger with buffered lines must not be released")
	}
}

// Writes racing with the idle release must not lose lines (run with -race).
func TestConcurrentWriteAndRelease(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 1)

	const lines = 2000
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < lines; i++ {
			fw.WriteMessage("racehost", fmt.Sprintf("line %d", i))
			if i%50 == 0 {
				time.Sleep(2 * time.Millisecond)
			}
		}
	}()
	done := make(chan struct{})
	flusherDone := make(chan struct{})
	go func() {
		defer close(flusherDone)
		for {
			select {
			case <-done:
				return
			default:
				fw.Flush()
				time.Sleep(time.Millisecond)
			}
		}
	}()
	wg.Wait()
	close(done)
	<-flusherDone
	fw.Flush()

	got := strings.Count(readFile(t, filepath.Join(fw.logDir, "racehost.log")), "\n")
	if got != lines {
		t.Fatalf("expected %d lines, got %d", lines, got)
	}
}

func TestKeepUnwrittenLimitsBuffer(t *testing.T) {
	fw, out := newTestFileWriter(t, 10, 0)
	hl := fw.getOrCreateHostLogger("full")
	hl.mutex.Lock()
	for i := 0; i < MaxBufferedLines+10; i++ {
		hl.buffer = append(hl.buffer, fmt.Sprintf("line %d", i))
	}
	// The first 5 lines were written before the error
	hl.keepUnwrittenLocked(5)
	n, first := len(hl.buffer), hl.buffer[0]
	hl.mutex.Unlock()

	if n != MaxBufferedLines {
		t.Fatalf("buffer has %d lines, want %d", n, MaxBufferedLines)
	}
	if first != "line 10" {
		t.Fatalf("oldest lines must be dropped first, buffer starts with %q", first)
	}
	if !strings.Contains(out.String(), "Write buffer full, dropped 5 oldest messages") {
		t.Fatalf("missing log:\n%s", out.String())
	}
}

func TestEmptyFileIsNotRotated(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	hl := fw.getOrCreateHostLogger("empty")
	hl.mutex.Lock()
	hl.rotateFileLocked(time.Now(), "size")
	hl.mutex.Unlock()

	entries, _ := os.ReadDir(fw.logDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "empty.") && e.Name() != "empty.log" {
			t.Fatalf("empty file was rotated to %s", e.Name())
		}
	}
}

// Two size rotations on the same day must not overwrite the archive of the
// first one (names as in Node.js: host.DATE.log, host.DATE.1.log, ...).
func TestRotationNamesDoNotCollideWithArchives(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	fw.config.SyslogFileSizeLimit = 100
	date := time.Now().Format("2006-01-02")

	waitFor := func(name string) {
		t.Helper()
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(filepath.Join(fw.logDir, name)); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s not created", name)
	}

	for round := 0; round < 3; round++ {
		// Fill the file beyond the limit, the next write rotates it
		for i := 0; i < 3; i++ {
			fw.WriteMessage("rot", fmt.Sprintf("round %d line %d %s", round, i, strings.Repeat("x", 40)))
		}
		fw.Flush()
	}
	waitFor("rot." + date + ".log.zip")
	waitFor("rot." + date + ".1.log.zip")

	entries, _ := os.ReadDir(fw.logDir)
	var archives []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".zip") {
			archives = append(archives, e.Name())
		}
	}
	if len(archives) < 2 {
		t.Fatalf("archives were overwritten: %v", archives)
	}
}

// A file last written on an earlier day is rotated under that day with the
// next message (e.g. after a restart past midnight), as in Node.js.
func TestExistingFileFromEarlierDayIsRotatedUnderItsDate(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	path := filepath.Join(fw.logDir, "old.log")
	if err := os.WriteFile(path, []byte("from yesterday\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().AddDate(0, 0, -1)
	os.Chtimes(path, yesterday, yesterday)

	fw.WriteMessage("old", "today")
	fw.Flush()

	rotated := filepath.Join(fw.logDir, "old."+yesterday.Format("2006-01-02")+".log")
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(rotated); err == nil {
			break
		}
		if _, err := os.Stat(rotated + ".zip"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := readFile(t, path); got != "today\n" {
		t.Fatalf("active file has %q, want only today's line", got)
	}
}

func TestCompressFileWritesCompleteArchive(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	dir := t.TempDir()
	src := filepath.Join(dir, "host.2026-12-01.log")
	content := strings.Repeat("line\n", 10000)
	if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := fw.compressFile(src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Error("original still exists")
	}
	if _, err := os.Stat(src + ".zip.tmp"); !os.IsNotExist(err) {
		t.Error("temporary archive left behind")
	}
	zr, err := zip.OpenReader(src + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != 1 || zr.File[0].Name != "host.2026-12-01.log" {
		t.Fatalf("entries = %v", zr.File)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, _ := io.ReadAll(rc)
	if string(got) != content {
		t.Error("archive content differs from the original")
	}
}

func TestCompressFileKeepsOriginalOnFailure(t *testing.T) {
	fw, _ := newTestFileWriter(t, 10, 0)
	dir := t.TempDir()
	src := filepath.Join(dir, "host.2026-12-01.log")
	if err := os.WriteFile(src, []byte("data\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The temporary archive cannot be created
	if err := os.Mkdir(src+".zip.tmp", 0o755); err != nil {
		t.Fatal(err)
	}

	if err := fw.compressFile(src); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := os.Stat(src); err != nil {
		t.Errorf("original was deleted: %v", err)
	}
	if _, err := os.Stat(src + ".zip"); !os.IsNotExist(err) {
		t.Error("archive exists after a failed compression")
	}
}
