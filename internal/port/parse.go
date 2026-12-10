package port

import (
	"encoding/csv"
	"regexp"
	"strconv"
	"strings"
)

const (
	exeSuffixLen        = 4
	minNetstatFields    = 5
	netstatAddrFieldIdx = 1
	netstatStateIdx     = 3
	netstatPIDFieldIdx  = 4
	minSSFields         = 5
	ssStateFieldIdx     = 1
	ssAddrFieldIdx      = 4
)

var (
	ssProcRE = regexp.MustCompile(`users:\(\("([^"]+)"`)
	ssPidRE  = regexp.MustCompile(`pid=([0-9]+)`)
)

func appendPortEntry(entries []portEntry, seen map[string]bool, cand portEntry, dkrMap map[string]string) []portEntry {
	if cname, ok := dkrMap[cand.Port]; ok {
		key := cand.Port + "\x00docker"
		if seen[key] {
			return entries
		}
		seen[key] = true
		return append(entries, portEntry{Port: cand.Port, Command: cname, PID: "docker", Addr: cand.Addr})
	}
	key := cand.Port + "\x00" + cand.PID
	if seen[key] {
		return entries
	}
	seen[key] = true
	return append(entries, cand)
}

func parseWindowsTasklistCSV(raw string) map[string]string {
	procMap := make(map[string]string)
	r := csv.NewReader(strings.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return procMap
	}
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		name := strings.TrimSpace(row[0])
		if len(name) > exeSuffixLen && strings.EqualFold(name[len(name)-exeSuffixLen:], ".exe") {
			name = name[:len(name)-exeSuffixLen]
		}
		pid := strings.TrimSpace(row[1])
		if pid != "" {
			procMap[pid] = name
		}
	}
	return procMap
}

func parseWindowsNetstat(raw string, taskMap, dkrMap map[string]string) []portEntry {
	seen := make(map[string]bool)
	var entries []portEntry

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < minNetstatFields {
			continue
		}
		if !strings.EqualFold(fields[0], "TCP") || !strings.EqualFold(fields[netstatStateIdx], "LISTENING") {
			continue
		}
		addr := fields[netstatAddrFieldIdx]
		idx := strings.LastIndex(addr, ":")
		if idx < 0 || idx+1 >= len(addr) {
			continue
		}
		p := addr[idx+1:]
		if _, err := strconv.Atoi(p); err != nil {
			continue
		}
		pid := fields[netstatPIDFieldIdx]
		proc := taskMap[pid]
		if proc == "" {
			proc = serviceNameFor(p)
			if proc == "" {
				proc = "-"
			}
		}
		entries = appendPortEntry(entries, seen, portEntry{Port: p, Command: proc, PID: pid, Addr: addr}, dkrMap)
	}
	return entries
}

func parseLsofListen(raw string, dkrMap map[string]string) []portEntry {
	seen := make(map[string]bool)
	var entries []portEntry

	for i, line := range strings.Split(raw, "\n") {
		if i == 0 || !strings.Contains(line, "(LISTEN)") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		addr := ""
		p := ""
		for _, f := range fields {
			if idx := strings.LastIndex(f, ":"); idx >= 0 && idx+1 < len(f) {
				cand := f[idx+1:]
				if _, err := strconv.Atoi(cand); err == nil {
					p = cand
					addr = f
				}
			}
		}
		if p == "" {
			continue
		}
		entries = appendPortEntry(entries, seen, portEntry{Port: p, Command: fields[0], PID: fields[1], Addr: addr}, dkrMap)
	}
	return entries
}

func parseSSListen(raw string, dkrMap map[string]string) []portEntry {
	seen := make(map[string]bool)
	var entries []portEntry

	for i, line := range strings.Split(raw, "\n") {
		if i == 0 {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < minSSFields || fields[ssStateFieldIdx] != "LISTEN" {
			continue
		}
		addr := fields[ssAddrFieldIdx]
		idx := strings.LastIndex(addr, ":")
		if idx < 0 || idx+1 >= len(addr) {
			continue
		}
		p := addr[idx+1:]
		if _, err := strconv.Atoi(p); err != nil {
			continue
		}
		proc := ""
		pid := ""
		if m := ssProcRE.FindStringSubmatch(line); len(m) == 2 {
			proc = m[1]
		}
		if m := ssPidRE.FindStringSubmatch(line); len(m) == 2 {
			pid = m[1]
		}
		if proc == "" {
			proc = serviceNameFor(p)
			if proc == "" {
				proc = "-"
			}
		}
		if pid == "" {
			pid = "-"
		}
		entries = appendPortEntry(entries, seen, portEntry{Port: p, Command: proc, PID: pid, Addr: addr}, dkrMap)
	}
	return entries
}
