// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

// SeverityNames are the short severity names (RFC 5424), index = severity.
var SeverityNames = []string{"EMERG", "ALERT", "CRIT", "ERR", "WARN", "NOTICE", "INFO", "DEBUG"}

// FacilityNames are the facility keywords (RFC 5424), index = facility.
var FacilityNames = []string{
	"kern", "user", "mail", "daemon", "auth", "syslog", "lpr", "news",
	"uucp", "cron", "authpriv", "ftp", "ntp", "security", "console", "solaris-cron",
	"local0", "local1", "local2", "local3", "local4", "local5", "local6", "local7",
}

// SeverityName returns the short name of a severity, or "-" if unknown.
func SeverityName(severity int) string {
	if severity >= 0 && severity < len(SeverityNames) {
		return SeverityNames[severity]
	}
	return "-"
}

// FacilityName returns the keyword of a facility, or "-" if unknown.
func FacilityName(facility int) string {
	if facility >= 0 && facility < len(FacilityNames) {
		return FacilityNames[facility]
	}
	return "-"
}
