// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package message

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// corpusCase is one file of test/contract/corpus: how the Node.js
// implementation (the reference) parsed and formatted a datagram. Written by
// test/contract/corpus.generator.js.
type corpusCase struct {
	Name     string `json:"name"`
	TimeZone string `json:"timeZone"`
	Datagram struct {
		Hex string `json:"hex"`
	} `json:"datagram"`
	ReceptionTime string  `json:"receptionTime"`
	SenderAddr    *string `json:"senderAddr"`
	Outputs       struct {
		Standard string `json:"standard"`
		Extended string `json:"extended"`
	} `json:"outputs"`
	Parsed struct {
		Format         string  `json:"format"`
		Hostname       string  `json:"hostname"`
		Priority       int     `json:"priority"`
		Facility       int     `json:"facility"`
		FacilityName   string  `json:"facilityName"`
		Level          int     `json:"level"`
		LevelName      string  `json:"levelName"`
		Tag            *string `json:"tag"`
		Message        string  `json:"message"`
		StructuredData *string `json:"structuredData"`
		Timestamp      string  `json:"timestamp"`
		ParseError     bool    `json:"parseError"`
	} `json:"parsed"`
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func loadCorpus(t *testing.T) []corpusCase {
	t.Helper()
	files, err := filepath.Glob("../../../test/contract/corpus/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("corpus not found: %v", err)
	}
	cases := make([]corpusCase, 0, len(files))
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var c corpusCase
		if err := json.Unmarshal(data, &c); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		cases = append(cases, c)
	}
	return cases
}

// Every datagram of the golden corpus must be parsed and formatted exactly
// like the Node.js implementation did it.
func TestGoldenCorpus(t *testing.T) {
	previous := time.Local
	t.Cleanup(func() { time.Local = previous })

	for _, c := range loadCorpus(t) {
		t.Run(c.Name, func(t *testing.T) {
			loc, err := time.LoadLocation(c.TimeZone)
			if err != nil {
				t.Skipf("no zoneinfo for %s", c.TimeZone)
			}
			time.Local = loc

			raw, err := hex.DecodeString(c.Datagram.Hex)
			if err != nil {
				t.Fatal(err)
			}
			reception, err := time.Parse(time.RFC3339Nano, c.ReceptionTime)
			if err != nil {
				t.Fatal(err)
			}

			msg := Parse(DecodeUTF8(raw), reception, orEmpty(c.SenderAddr))
			p := c.Parsed
			check := func(field string, got, want any) {
				t.Helper()
				if got != want {
					t.Errorf("%s =\n  %#v\nwant\n  %#v", field, got, want)
				}
			}
			check("format", msg.Format, p.Format)
			check("hostname", msg.Hostname, p.Hostname)
			check("priority", msg.Priority, p.Priority)
			check("facility", msg.Facility, p.Facility)
			check("facilityName", msg.FacilityName, p.FacilityName)
			check("level", msg.Level, p.Level)
			check("levelName", msg.LevelName, p.LevelName)
			check("tag", msg.Tag, orEmpty(p.Tag))
			check("message", msg.Content, p.Message)
			check("structuredData", orEmpty(msg.StructuredData), orEmpty(p.StructuredData))
			check("structuredData present", msg.StructuredData != nil, p.StructuredData != nil)
			check("timestamp", msg.Timestamp.UTC().Format("2006-01-02T15:04:05.000Z"), p.Timestamp)
			check("parseError", msg.ParseError, p.ParseError)
			check("sender", orEmpty(msg.SenderAddress), orEmpty(c.SenderAddr))
			check("standard line", msg.FormatLine("standard"), c.Outputs.Standard)
			check("extended line", msg.FormatLine("extended"), c.Outputs.Extended)
		})
	}
}
