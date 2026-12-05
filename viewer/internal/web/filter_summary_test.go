// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"testing"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

func TestMessagesFilterSummary(t *testing.T) {
	page := store.Page{Messages: make([]store.Message, 3)}
	tests := []struct {
		name string
		view MessagesView
		want string
	}{
		{"default range", MessagesView{Form: MessagesForm{Range: "24h"}, Page: page}, "Last 24 hours · 3 messages"},
		{"no filter", MessagesView{Form: MessagesForm{Range: "all"}}, "no filter"},
		{"all filters", MessagesView{Form: MessagesForm{Range: "1h", Host: "poysbrunn", Severity: "4", Facility: "3", Tag: "sshd", Text: "fail"}, Page: page},
			"Last hour · poysbrunn · " + severityName(4) + " or worse · " + facilityName(3) + " · tag sshd · “fail” · 3 messages"},
		{"query failed", MessagesView{Form: MessagesForm{Range: "all", Host: "a"}, Error: "boom"}, "a"},
	}
	for _, tt := range tests {
		if got := tt.view.FilterSummary(); got != tt.want {
			t.Errorf("%s: FilterSummary() = %q, want %q", tt.name, got, tt.want)
		}
	}
	if !(MessagesView{Error: "boom"}).KeepFilterOpen() || (MessagesView{}).KeepFilterOpen() {
		t.Error("KeepFilterOpen must follow view.Error")
	}
}

func TestLiveFilterSummary(t *testing.T) {
	if got := (LiveView{}).FilterSummary(); got != "no filter" {
		t.Errorf("empty: %q", got)
	}
	want := "poysbrunn · " + severityName(3) + " or worse · “link down”"
	if got := (LiveView{Form: LiveForm{Host: "poysbrunn", Severity: "3", Text: "link down"}}).FilterSummary(); got != want {
		t.Errorf("FilterSummary() = %q, want %q", got, want)
	}
}
