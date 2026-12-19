package scconfig

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// LogCompletion summarises completed contract instances reconstructed from PUB logs.
type LogCompletion struct {
	DefinitionID string `json:"definitionId,omitempty"`
	DebugName    string `json:"debugName,omitempty"`
	Title        string `json:"title,omitempty"`
	Count        int    `json:"count"`
	LastAt       string `json:"lastAt,omitempty"`
}

// LogHistory aggregates contract completions, titles, and blueprint drops from PUB Star Citizen logs.
type LogHistory struct {
	LogsFound         int             `json:"logsFound"`
	PubLogs           int             `json:"pubLogs"`
	SkippedNonPubLogs int             `json:"skippedNonPubLogs"`
	Completions       []LogCompletion `json:"completions"`
	AcceptedTitles    []string        `json:"acceptedTitles"`
	Blueprints        []string        `json:"blueprints"`
	ScannedAt         int64           `json:"scannedAt"`
}

var (
	reEnvTrace   = regexp.MustCompile(`\[Trace\]\s+Environment:\s+(\S+)`)
	reEnvTag     = regexp.MustCompile(`--envtag='([^']+)'`)
	reEnvSession = regexp.MustCompile(`@env_session:\s+'([^']+)'`)
	reMarkerDef  = regexp.MustCompile(`missionId \[([^\]]+)\],.*?contract \[([^\]]+)\], contractDefinitionId\[([^\]]+)\]`)
	reMissionEnd = regexp.MustCompile(`<MissionEnded>.*mission_id ([0-9a-fA-F-]+) - mission_state (MISSION_STATE_\w+)`)
	reNotifAdded = regexp.MustCompile(`Added notification "([^"]+)".*MissionId: \[([^\]]+)\]`)
	reHtmlTag    = regexp.MustCompile(`<[^>]+>`)
	reRepSuffix  = regexp.MustCompile(`\s*\[[^\]]*(?:Rep|BP)[^\]]*\]\*?`)
	reTailStar   = regexp.MustCompile(`\s*\*+\s*$`)
	reMultiSpace = regexp.MustCompile(`\s+`)
)

// CleanContractTitle strips CryEngine markup and trailing [Rep]/[BP]* suffixes from notification titles.
func CleanContractTitle(raw string) string {
	s := reHtmlTag.ReplaceAllString(raw, "")
	s = reRepSuffix.ReplaceAllString(s, "")
	s = reTailStar.ReplaceAllString(s, "")
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.Trim(s, " :-\t")
}

// DiscoverLogFiles finds Game.log and archived Game Build logs across all Star Citizen channels.
func DiscoverLogFiles(customPath string) []string {
	channels := DiscoverChannels(customPath)
	seen := make(map[string]struct{})
	var files []string

	add := func(p string) {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			return
		}
		clean := filepath.Clean(p)
		key := clean
		if filepath.Separator == '\\' {
			key = strings.ToLower(key)
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		files = append(files, clean)
	}

	for _, ch := range channels {
		add(filepath.Join(ch.Dir, "Game.log"))
		lbDir := filepath.Join(ch.Dir, "logbackups")
		entries, err := os.ReadDir(lbDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(strings.ToLower(name), ".log") && strings.HasPrefix(strings.ToLower(name), "game") {
				add(filepath.Join(lbDir, name))
			}
		}
	}

	sort.Slice(files, func(i, j int) bool {
		ia, ea := os.Stat(files[i])
		ib, eb := os.Stat(files[j])
		if ea == nil && eb == nil && !ia.ModTime().Equal(ib.ModTime()) {
			return ia.ModTime().Before(ib.ModTime())
		}
		return files[i] < files[j]
	})
	return files
}

// ScanLogHistory discovers local Star Citizen logs and extracts PUB-only history.
func ScanLogHistory(customPath string) LogHistory {
	return ScanLogHistoryFromFiles(DiscoverLogFiles(customPath))
}

type completedEvent struct {
	instanceID string
	timestamp  string
}

type defMeta struct {
	definitionID string
	debugName    string
}

// ScanLogHistoryFromFiles scans the supplied Star Citizen log files and keeps only PUB sessions.
func ScanLogHistoryFromFiles(files []string) LogHistory {
	out := LogHistory{
		LogsFound:      len(files),
		Completions:    []LogCompletion{},
		AcceptedTitles: []string{},
		Blueprints:     []string{},
		ScannedAt:      time.Now().UnixMilli(),
	}

	missionDefs := make(map[string]defMeta)
	missionTitles := make(map[string]string)
	var completed []completedEvent
	acceptedSet := make(map[string]struct{})
	bpSet := make(map[string]struct{})

	for _, path := range files {
		parseSingleLog(path, &out, missionDefs, missionTitles, &completed, acceptedSet, bpSet)
	}

	type groupKey struct {
		defID string
		title string
	}
	type groupAgg struct {
		debugName string
		count     int
		lastAt    string
	}
	groups := make(map[groupKey]*groupAgg)
	seenInstances := make(map[string]struct{})

	for _, ev := range completed {
		if _, dup := seenInstances[ev.instanceID]; dup {
			continue
		}
		seenInstances[ev.instanceID] = struct{}{}

		meta := missionDefs[ev.instanceID]
		title := missionTitles[ev.instanceID]
		if meta.definitionID == "" && title == "" {
			continue
		}
		k := groupKey{defID: meta.definitionID, title: title}
		agg, ok := groups[k]
		if !ok {
			agg = &groupAgg{debugName: meta.debugName}
			groups[k] = agg
		} else if agg.debugName == "" && meta.debugName != "" {
			agg.debugName = meta.debugName
		}
		agg.count++
		if ev.timestamp > agg.lastAt {
			agg.lastAt = ev.timestamp
		}
	}

	for k, agg := range groups {
		out.Completions = append(out.Completions, LogCompletion{
			DefinitionID: k.defID,
			DebugName:    agg.debugName,
			Title:        k.title,
			Count:        agg.count,
			LastAt:       agg.lastAt,
		})
	}
	sort.Slice(out.Completions, func(i, j int) bool {
		if out.Completions[i].Count != out.Completions[j].Count {
			return out.Completions[i].Count > out.Completions[j].Count
		}
		if out.Completions[i].Title != out.Completions[j].Title {
			return out.Completions[i].Title < out.Completions[j].Title
		}
		return out.Completions[i].DefinitionID < out.Completions[j].DefinitionID
	})

	for t := range acceptedSet {
		out.AcceptedTitles = append(out.AcceptedTitles, t)
	}
	sort.Strings(out.AcceptedTitles)

	for b := range bpSet {
		out.Blueprints = append(out.Blueprints, b)
	}
	sort.Strings(out.Blueprints)

	return out
}

func parseSingleLog(
	path string,
	out *LogHistory,
	missionDefs map[string]defMeta,
	missionTitles map[string]string,
	completed *[]completedEvent,
	acceptedSet map[string]struct{},
	bpSet map[string]struct{},
) {
	f, err := os.Open(path)
	if err != nil {
		out.SkippedNonPubLogs++
		return
	}
	defer f.Close()

	reader := bufio.NewReaderSize(f, 64*1024)
	var envTrace, envTag, envSess string
	headerLines := make([]string, 0, 60)
	decided := false

	for {
		lineBytes, tooLong, err := readLineBounded(reader, 4096)
		if len(lineBytes) > 0 && !tooLong {
			line := string(lineBytes)
			if !decided {
				if m := reEnvTrace.FindStringSubmatch(line); len(m) == 2 {
					envTrace = m[1]
				}
				if m := reEnvTag.FindStringSubmatch(line); len(m) == 2 {
					envTag = m[1]
				}
				if m := reEnvSession.FindStringSubmatch(line); len(m) == 2 {
					envSess = m[1]
				}
				headerLines = append(headerLines, line)
				if len(headerLines) >= 60 {
					decided = true
					if !headerIsPub(envTrace, envTag, envSess) {
						out.SkippedNonPubLogs++
						return
					}
					out.PubLogs++
					for _, hl := range headerLines {
						if !strings.Contains(hl, "[SPAM") {
							parseLogLine(hl, missionDefs, missionTitles, completed, acceptedSet, bpSet)
						}
					}
					headerLines = nil
				}
			} else if !strings.Contains(line, "[SPAM") {
				parseLogLine(line, missionDefs, missionTitles, completed, acceptedSet, bpSet)
			}
		}
		if err == io.EOF || err != nil {
			break
		}
	}

	if !decided {
		if !headerIsPub(envTrace, envTag, envSess) {
			out.SkippedNonPubLogs++
			return
		}
		out.PubLogs++
		for _, hl := range headerLines {
			if !strings.Contains(hl, "[SPAM") {
				parseLogLine(hl, missionDefs, missionTitles, completed, acceptedSet, bpSet)
			}
		}
	}
}

func headerIsPub(envTrace, envTag, envSess string) bool {
	if strings.EqualFold(envTrace, "PUB") || strings.EqualFold(envTag, "PUB") {
		return true
	}
	return strings.HasPrefix(strings.ToLower(envSess), "pub-")
}

// readLineBounded reads up to maxLen bytes of the current line, discarding the rest if longer.
func readLineBounded(r *bufio.Reader, maxLen int) ([]byte, bool, error) {
	frag, err := r.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		return bytes.TrimRight(frag, "\r\n"), len(frag) > maxLen, err
	}
	tooLong := true
	for err == bufio.ErrBufferFull {
		_, err = r.ReadSlice('\n')
	}
	return nil, tooLong, err
}

func parseLogLine(
	line string,
	missionDefs map[string]defMeta,
	missionTitles map[string]string,
	completed *[]completedEvent,
	acceptedSet map[string]struct{},
	bpSet map[string]struct{},
) {
	if strings.Contains(line, "contractDefinitionId") {
		if m := reMarkerDef.FindStringSubmatch(line); len(m) == 4 {
			instID := strings.ToLower(m[1])
			missionDefs[instID] = defMeta{
				definitionID: strings.ToLower(m[3]),
				debugName:    m[2],
			}
		}
		return
	}
	if strings.Contains(line, "<MissionEnded>") {
		if m := reMissionEnd.FindStringSubmatch(line); len(m) == 3 && m[2] == "MISSION_STATE_COMPLETED" {
			ts := ""
			if len(line) >= 26 && line[0] == '<' {
				if end := strings.IndexByte(line, '>'); end > 1 {
					ts = line[1:end]
				}
			}
			*completed = append(*completed, completedEvent{
				instanceID: strings.ToLower(m[1]),
				timestamp:  ts,
			})
		}
		return
	}
	if strings.Contains(line, "<SHUDEvent_OnNotification>") {
		if m := reNotifAdded.FindStringSubmatch(line); len(m) == 3 {
			notif := m[1]
			mid := strings.ToLower(m[2])
			switch {
			case strings.HasPrefix(notif, "Contract Complete:"):
				clean := CleanContractTitle(notif[len("Contract Complete:"):])
				if clean != "" && mid != "00000000-0000-0000-0000-000000000000" {
					missionTitles[mid] = clean
				}
			case strings.HasPrefix(notif, "Contract Accepted:"):
				clean := CleanContractTitle(notif[len("Contract Accepted:"):])
				if clean != "" {
					acceptedSet[clean] = struct{}{}
					if mid != "00000000-0000-0000-0000-000000000000" && missionTitles[mid] == "" {
						missionTitles[mid] = clean
					}
				}
			case strings.HasPrefix(notif, "Received Blueprint:"):
				bp := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(notif[len("Received Blueprint:"):]), ":"))
				if bp != "" {
					bpSet[bp] = struct{}{}
				}
			}
		}
	}
}
