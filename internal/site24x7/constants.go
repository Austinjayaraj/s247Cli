// Package site24x7 holds Site24x7 constants and the compact shapes s247cli
// prints. Constants are from https://www.site24x7.com/help/api/#constants
// (Status, State and Monitor Type tables); see testdata/docs.
package site24x7

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Monitor status IDs ("status" in current status responses).
const (
	StatusDown        = 0
	StatusUp          = 1
	StatusTrouble     = 2
	StatusCritical    = 3
	StatusSuspended   = 5
	StatusMaintenance = 7
	StatusDiscovery   = 9
	StatusConfigError = 10
)

// statusNames maps status IDs to the CLI's names. The names match the keys of
// GET /monitors/status/count.
var statusNames = map[int]string{
	StatusDown:        "down",
	StatusUp:          "up",
	StatusTrouble:     "trouble",
	StatusCritical:    "critical",
	StatusSuspended:   "suspended",
	StatusMaintenance: "maintenance",
	StatusDiscovery:   "discovery",
	StatusConfigError: "configuration_error",
}

// statusAliases are extra accepted spellings for --status.
var statusAliases = map[string]int{
	"config_error": StatusConfigError,
	"config-error": StatusConfigError,
	"configerror":  StatusConfigError,
	"maint":        StatusMaintenance,
}

// StatusName returns the CLI name for a status ID, or "unknown(<id>)".
func StatusName(id int) string {
	if n, ok := statusNames[id]; ok {
		return n
	}
	return "unknown(" + strconv.Itoa(id) + ")"
}

// StatusNames lists valid status names in ID order.
func StatusNames() []string {
	ids := make([]int, 0, len(statusNames))
	for id := range statusNames {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = statusNames[id]
	}
	return out
}

// ParseStatus turns a name (or numeric ID) into a status ID.
func ParseStatus(s string) (int, error) {
	k := strings.ToLower(strings.TrimSpace(s))
	for id, n := range statusNames {
		if n == k {
			return id, nil
		}
	}
	if id, ok := statusAliases[k]; ok {
		return id, nil
	}
	if id, err := strconv.Atoi(k); err == nil {
		if _, ok := statusNames[id]; ok {
			return id, nil
		}
	}
	return 0, fmt.Errorf("unknown status %q (valid: %s)", s, strings.Join(StatusNames(), ", "))
}

// ParseStatusList parses a comma-separated status list into sorted unique IDs.
func ParseStatusList(s string) ([]int, error) {
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		id, err := ParseStatus(part)
		if err != nil {
			return nil, err
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Ints(out)
	return out, nil
}

// ProblemStatuses are the statuses `s247cli status` shows by default.
var ProblemStatuses = []int{StatusDown, StatusTrouble, StatusCritical, StatusConfigError}

// Monitor state IDs ("state" in monitor configuration).
const (
	StateActive    = 0
	StateSuspended = 5
)

// StateName returns "active", "suspended" or "unknown(<id>)".
func StateName(id int) string {
	switch id {
	case StateActive:
		return "active"
	case StateSuspended:
		return "suspended"
	}
	return "unknown(" + strconv.Itoa(id) + ")"
}

// MonitorTypes maps common monitor type codes to their labels. The full
// list is long; unknown codes are passed through unchanged.
var MonitorTypes = map[string]string{
	"URL":         "Website",
	"HOMEPAGE":    "Web Page Speed (Browser)",
	"URL-SEQ":     "Web Transaction",
	"REALBROWSER": "Web Transaction (Browser)",
	"RESTAPI":     "REST API",
	"FILEUPLOAD":  "File Upload",
	"GRPC":        "gRPC",
	"SSL_CERT":    "SSL/TLS Certificate",
	"PING":        "Ping",
	"PORT":        "Port (Custom Protocol)",
	"UDP":         "UDP",
	"DNS":         "DNS Server",
	"PORT-POP":    "POP Server",
	"PORT-SMTP":   "SMTP Server",
	"PORT_FTP":    "FTP Server",
	"SMTP":        "Mail Delivery",
	"FTP":         "FTP Transfer",
	"SERVER":      "Server Monitor",
	"MSEXCHANGE":  "MS Exchange Monitor",
	"AMAZON":      "Amazon Cloud Services Monitor",
	"EC2INSTANCE": "EC2 Server Instance Monitor",
	"RDSINSTANCE": "RDS Instance Monitor",
}

// NormalizeType upper-cases a monitor type code; it does not reject unknown
// codes, because Site24x7 has many more than MonitorTypes lists.
func NormalizeType(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
