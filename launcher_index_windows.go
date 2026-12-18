package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"syscall"
	"unicode"
	"unsafe"
)

type launchApp struct {
	Name  string
	AppID string
}

func listLaunchApps(ctx context.Context) ([]launchApp, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		return nil, errors.New("找不到 Windows 应用索引")
	}
	const query = `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); ConvertTo-Json -InputObject @(Get-StartApps | Select-Object Name, AppID) -Compress`
	cmd := exec.CommandContext(ctx, filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoProfile", "-NonInteractive", "-Command", query)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("读取开始菜单应用：%w", err)
	}
	var apps []launchApp
	if err := json.Unmarshal(output, &apps); err != nil {
		return nil, fmt.Errorf("解析应用索引：%w", err)
	}
	seen := make(map[string]bool)
	result := apps[:0]
	for _, app := range apps {
		app.Name = strings.TrimSpace(app.Name)
		id := strings.ToLower(app.AppID)
		if app.Name == "" || id == "" || seen[id] {
			continue
		}
		seen[id] = true
		result = append(result, app)
	}
	return result, nil
}

func matchLaunchApps(apps []launchApp, query string, pinned, recent []string) []launchApp {
	type ranked struct {
		app   launchApp
		score int
	}
	trimmed := strings.ToLower(strings.TrimSpace(query))
	var expression *regexp.Regexp
	if trimmed != "" {
		expression = compileLaunchRegex(trimmed)
	}
	tokens := strings.Fields(trimmed)
	var matches []ranked
	for _, app := range apps {
		var score int
		switch {
		case trimmed == "":
			if index := slices.Index(pinned, app.AppID); index >= 0 {
				score = 3000 - index
			} else if index := slices.Index(recent, app.AppID); index >= 0 {
				score = 2000 - index
			}
		case expression != nil:
			if !expression.MatchString(app.Name) && !expression.MatchString(app.AppID) {
				continue
			}
			score = 600
		default:
			matched, ok := launchMatchScore(app, trimmed, tokens)
			if !ok {
				continue
			}
			score = matched
			if index := slices.Index(pinned, app.AppID); index >= 0 {
				score += 40
			} else if index := slices.Index(recent, app.AppID); index >= 0 {
				score += max(4, 16-index)
			}
		}
		matches = append(matches, ranked{app, score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return strings.ToLower(matches[i].app.Name) < strings.ToLower(matches[j].app.Name)
	})
	result := make([]launchApp, len(matches))
	for i := range result {
		result[i] = matches[i].app
	}
	return result
}

func launchInitials(name string) string {
	var initials strings.Builder
	inWord := false
	for _, r := range name {
		if unicode.Is(unicode.Han, r) {
			inWord = false
			if readings := launchPinyinReadings(r); len(readings) > 0 {
				initials.WriteByte(readings[0][0])
			}
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				initials.WriteRune(unicode.ToLower(r))
				inWord = true
			}
			continue
		}
		inWord = false
	}
	return initials.String()
}

func compileLaunchRegex(query string) *regexp.Regexp {
	if len(query) < 3 || query[0] != '/' || query[len(query)-1] != '/' {
		return nil
	}
	pattern := strings.TrimSpace(query[1 : len(query)-1])
	if pattern == "" {
		return nil
	}
	expression, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil
	}
	return expression
}

func containsHan(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func launchMatchScore(app launchApp, query string, tokens []string) (int, bool) {
	name := strings.ToLower(app.Name)
	id := strings.ToLower(app.AppID)
	var form *launchPinyinForm
	if containsHan(name) {
		parsed := newLaunchPinyinForm(name)
		form = &parsed
	}
	if len(tokens) == 1 {
		score := launchTokenScore(name, id, tokens[0], form)
		return score, score > 0
	}
	best := launchWholeScore(name, id, query)
	all := true
	minScore := 0
	for _, token := range tokens {
		score := launchTokenScore(name, id, token, form)
		if score == 0 {
			all = false
			break
		}
		if minScore == 0 || score < minScore {
			minScore = score
		}
	}
	if all {
		score := max(1, minScore-5*(len(tokens)-1))
		if score > best {
			best = score
		}
	}
	return best, best > 0
}

func launchWholeScore(name, id, query string) int {
	switch {
	case name == query:
		return 1200
	case strings.HasPrefix(name, query):
		return 1050
	case launchWordPrefix(name, query):
		return 960
	case strings.Contains(name, query):
		return 900
	case strings.Contains(id, query):
		return 440
	}
	return 0
}

func launchTokenScore(name, id, token string, form *launchPinyinForm) int {
	best := 0
	switch {
	case name == token:
		best = 1200
	case strings.HasPrefix(name, token):
		best = 1050
	case launchWordPrefix(name, token):
		best = 960
	case strings.Contains(name, token):
		best = 900
	}
	if initials := launchInitials(name); initials != "" {
		switch {
		case initials == token:
			best = max(best, 820)
		case strings.HasPrefix(initials, token):
			best = max(best, 800)
		case strings.Contains(initials, token):
			best = max(best, 730)
		}
	}
	if form != nil {
		if ok, fromStart := form.containsSpelling(token); ok {
			if fromStart {
				best = max(best, 690)
			} else {
				best = max(best, 630)
			}
		}
		if ok, fromStart := form.containsInitials(token); ok {
			if fromStart {
				best = max(best, 640)
			} else {
				best = max(best, 580)
			}
		}
	}
	switch {
	case id == token:
		best = max(best, 520)
	case strings.HasPrefix(id, token):
		best = max(best, 500)
	case strings.Contains(id, token):
		best = max(best, 440)
	}
	if best == 0 && len([]rune(token)) >= 2 && !strings.Contains(token, " ") && fuzzyLaunchName(name, token) {
		best = 330
	}
	return best
}

func launchWordPrefix(name, token string) bool {
	if token == "" {
		return false
	}
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if strings.HasPrefix(word, token) {
			return true
		}
	}
	return false
}

type launchPinyinForm struct {
	choices [][]string
}

func newLaunchPinyinForm(text string) launchPinyinForm {
	var choices [][]string
	var word strings.Builder
	flush := func() {
		if word.Len() == 0 {
			return
		}
		choices = append(choices, []string{word.String()})
		word.Reset()
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flush()
			if readings := launchPinyinReadings(r); len(readings) > 0 {
				choices = append(choices, readings)
			} else {
				choices = append(choices, []string{""})
			}
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			word.WriteRune(unicode.ToLower(r))
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flush()
			choices = append(choices, []string{""})
		default:
			flush()
		}
	}
	flush()
	return launchPinyinForm{choices: choices}
}

func (form launchPinyinForm) containsSpelling(query string) (ok, fromStart bool) {
	if query == "" || len(form.choices) == 0 {
		return false, false
	}
	memo := make(map[[2]int]bool, len(form.choices)*2)
	var advance func(ci int, spelling string, offset, qi int) bool
	var fromBoundary func(ci, qi int) bool
	advance = func(ci int, spelling string, offset, qi int) bool {
		for offset < len(spelling) && qi < len(query) {
			if spelling[offset] != query[qi] {
				return false
			}
			offset++
			qi++
		}
		if qi == len(query) {
			return true
		}
		return fromBoundary(ci+1, qi)
	}
	fromBoundary = func(ci, qi int) bool {
		if qi == len(query) {
			return true
		}
		if ci >= len(form.choices) {
			return false
		}
		key := [2]int{ci, qi}
		if result, seen := memo[key]; seen {
			return result
		}
		memo[key] = false
		result := false
		for _, spelling := range form.choices[ci] {
			if spelling == "" || spelling[0] != query[qi] {
				continue
			}
			if advance(ci, spelling, 0, qi) {
				result = true
				break
			}
		}
		memo[key] = result
		return result
	}
	for _, spelling := range form.choices[0] {
		if spelling == "" || spelling[0] != query[0] {
			continue
		}
		if advance(0, spelling, 0, 0) {
			return true, true
		}
	}
	for ci := range form.choices {
		for _, spelling := range form.choices[ci] {
			for offset := 0; offset < len(spelling); offset++ {
				if spelling[offset] != query[0] {
					continue
				}
				if advance(ci, spelling, offset, 0) {
					return true, false
				}
			}
		}
	}
	return false, false
}

func (form launchPinyinForm) containsInitials(query string) (ok, fromStart bool) {
	if query == "" || len(form.choices) == 0 {
		return false, false
	}
	sets := make([][]byte, len(form.choices))
	for i, choices := range form.choices {
		for _, choice := range choices {
			if choice == "" {
				continue
			}
			initial := choice[0]
			if !slices.Contains(sets[i], initial) {
				sets[i] = append(sets[i], initial)
			}
		}
	}
	qi := 0
	for ci := 0; ci < len(sets) && qi < len(query); ci++ {
		if !slices.Contains(sets[ci], query[qi]) {
			break
		}
		qi++
	}
	if qi == len(query) {
		return true, true
	}
	for start := 1; start < len(sets); start++ {
		qi = 0
		for ci := start; ci < len(sets) && qi < len(query); ci++ {
			if !slices.Contains(sets[ci], query[qi]) {
				break
			}
			qi++
		}
		if qi == len(query) {
			return true, false
		}
	}
	return false, false
}

func fuzzyLaunchName(name, query string) bool {
	wanted := []rune(query)
	if len(wanted) < 2 || strings.Contains(query, " ") {
		return false
	}
	for _, r := range name {
		if r == wanted[0] {
			wanted = wanted[1:]
			if len(wanted) == 0 {
				return true
			}
		}
	}
	return false
}

var launchKnownFolders = map[string]string{
	"{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}": "System32",
	"{D65231B0-B2F1-4857-A4CE-A8E7C6EA7D27}": "System32",
	"{F38BF404-1D43-42F2-9305-67DE0B28FC23}": "Windows",
	"{6D809377-6AF0-444B-8957-A3773F02200E}": "Program Files",
	"{905E63B6-C1BF-494E-B29C-65B732D3D21A}": "Program Files",
	"{7C5A40EF-A0FB-4BFC-874A-C0F2E0B9FA8E}": "Program Files (x86)",
	"{C1BAE2D0-10DF-4334-BEDD-7AA20B227A9D}": "Common Files",
}

func launchAppSubtitle(app launchApp) string {
	id := app.AppID
	if strings.HasPrefix(id, "Microsoft.AutoGenerated.") {
		return "Windows 系统应用"
	}
	if strings.Contains(id, `:\`) {
		return id
	}
	if strings.HasPrefix(id, "{") {
		if index := strings.Index(id, `}\`); index >= 0 {
			folder, rest := id[:index+1], id[index+2:]
			if name, ok := launchKnownFolders[folder]; ok {
				return name + `\` + rest
			}
			return rest
		}
	}
	if pkg, entry, ok := strings.Cut(id, "!"); ok {
		if base, _, cut := strings.Cut(pkg, "_"); cut {
			pkg = base
		}
		if entry == "App" || entry == "" {
			return pkg
		}
		return pkg + " · " + entry
	}
	return id
}

var executeLaunchApp = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW")

type launchExecuteInfo struct {
	size, mask                          uint32
	window, verb, file, parameters, dir uintptr
	show                                int32
	instance, item, class, classKey     uintptr
	hotkey                              uint32
	icon, process                       uintptr
}

func launchIndexedApp(app launchApp, owner uintptr) error {
	const invokeItem, suppressErrorUI = 0x0000000C, 0x00000400
	target, err := syscall.UTF16PtrFromString(`shell:AppsFolder\` + app.AppID)
	if err != nil {
		return err
	}
	info := launchExecuteInfo{size: uint32(unsafe.Sizeof(launchExecuteInfo{})),
		mask: invokeItem | suppressErrorUI, window: owner, file: uintptr(unsafe.Pointer(target)), show: 1}
	ok, _, err := executeLaunchApp.Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(target)
	if ok == 0 {
		return fmt.Errorf("无法启动 %s：%w", app.Name, err)
	}
	return nil
}
