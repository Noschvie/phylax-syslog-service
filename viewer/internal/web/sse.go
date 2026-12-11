// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// eventStream writes server-sent events (text/event-stream).
type eventStream struct {
	w        io.Writer
	rc       *http.ResponseController
	ctx      context.Context
	location *time.Location
	buf      bytes.Buffer
}

// message sends one message as rendered table row. The event id lets the
// browser resume after a reconnect.
func (s *eventStream) message(m store.Message) error {
	s.buf.Reset()
	if err := messageRow(m, s.location, detailLink(m.ID), recentHostLink(m.Hostname), false, true).Render(s.ctx, &s.buf); err != nil {
		return err
	}
	var event strings.Builder
	event.WriteString("id: " + strconv.FormatInt(m.ID, 10) + "\n")
	// A data field ends at a line break; a multi-line payload is sent as
	// several data lines, which the browser joins with "\n".
	for line := range strings.SplitSeq(strings.ReplaceAll(s.buf.String(), "\r", ""), "\n") {
		event.WriteString("data: " + line + "\n")
	}
	event.WriteString("\n")
	_, err := io.WriteString(s.w, event.String())
	return err
}

func (s *eventStream) retry(milliseconds int) error {
	_, err := fmt.Fprintf(s.w, "retry: %d\n\n", milliseconds)
	return err
}

func (s *eventStream) comment(text string) error {
	if _, err := fmt.Fprintf(s.w, ": %s\n\n", text); err != nil {
		return err
	}
	return s.flush()
}

func (s *eventStream) flush() error {
	return s.rc.Flush()
}
