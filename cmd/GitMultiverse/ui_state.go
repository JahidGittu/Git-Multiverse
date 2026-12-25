package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

var uiStateMu sync.Mutex

// ProjectGroup lets users organize related local repositories into a named project view.
type ProjectGroup struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	RepoPaths   []string `json:"repoPaths"`
}

// WorkbenchUIState stores persistent desktop window dimensions, zoom level, theme/density,
// pinned/grouped projects, panel visibility, and last active context across restarts.
type WorkbenchUIState struct {
	VisualSpecVersion int            `json:"visualSpecVersion,omitempty"`
	WindowWidth       int            `json:"windowWidth"`
	WindowHeight      int            `json:"windowHeight"`
	Maximized         bool           `json:"maximized"`
	ZoomLevel         float64        `json:"zoomLevel"`
	Theme             string         `json:"theme"`
	Density           string         `json:"density,omitempty"`
	CodeFontSize      int            `json:"codeFontSize,omitempty"`
	ExplorerOpen      bool           `json:"explorerOpen"`
	OutputOpen        bool           `json:"outputOpen"`
	ActiveTab         string         `json:"activeTab"`
	ActiveRepo        string         `json:"activeRepo"`
	AccountsSub       string         `json:"accountsSub"`
	ReposSub          string         `json:"reposSub"`
	SystemSub         string         `json:"systemSub"`
	ScanRoots         []string       `json:"scanRoots,omitempty"`
	PinnedRepos       []string       `json:"pinnedRepos,omitempty"`
	ProjectGroups     []ProjectGroup `json:"projectGroups,omitempty"`
}

const currentVisualSpecVersion = 2

func defaultWorkbenchUIState() WorkbenchUIState {
	return WorkbenchUIState{
		VisualSpecVersion: currentVisualSpecVersion,
		WindowWidth:       1280,
		WindowHeight:      820,
		Maximized:         false,
		ZoomLevel:         1.0,
		Theme:             "light",
		Density:           "comfortable",
		CodeFontSize:      13,
		ExplorerOpen:      true,
		OutputOpen:        false,
		ActiveTab:         "overview",
		AccountsSub:       "profiles",
		ReposSub:          "clone",
		SystemSub:         "general",
	}
}

func workbenchStateFilePath() string {
	if override := os.Getenv("GITM_UI_STATE_FILE"); override != "" {
		return override
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "gitmultiverse", "workbench_state.json")
}

func normalizeWorkbenchUIState(st WorkbenchUIState) WorkbenchUIState {
	def := defaultWorkbenchUIState()
	if st.VisualSpecVersion < currentVisualSpecVersion {
		// Upgrade legacy pre-spec dark default once so upgraded installations open in the design-matched theme;
		// user theme toggles afterward save VisualSpecVersion = 2 and persist indefinitely.
		if st.Theme == "" || st.Theme == "dark" {
			st.Theme = def.Theme
		}
		st.VisualSpecVersion = currentVisualSpecVersion
	}
	if st.WindowWidth < 820 || st.WindowWidth > 3840 {
		st.WindowWidth = def.WindowWidth
	}
	if st.WindowHeight < 560 || st.WindowHeight > 2400 {
		st.WindowHeight = def.WindowHeight
	}
	if st.ZoomLevel < 0.70 || st.ZoomLevel > 1.60 {
		if st.ZoomLevel <= 0 {
			st.ZoomLevel = def.ZoomLevel
		} else if st.ZoomLevel < 0.70 {
			st.ZoomLevel = 0.70
		} else {
			st.ZoomLevel = 1.60
		}
	}
	switch st.Theme {
	case "light", "dark", "system":
	default:
		st.Theme = def.Theme
	}
	if st.Density != "compact" {
		st.Density = "comfortable"
	}
	if st.CodeFontSize < 12 || st.CodeFontSize > 16 {
		st.CodeFontSize = def.CodeFontSize
	}
	switch st.ActiveTab {
	case "overview", "projects", "workspace", "accounts", "devices", "repos", "rules", "guard", "system":
	default:
		st.ActiveTab = def.ActiveTab
	}
	if st.AccountsSub == "" {
		st.AccountsSub = def.AccountsSub
	}
	if st.ReposSub == "" {
		st.ReposSub = def.ReposSub
	}
	if st.SystemSub == "" {
		st.SystemSub = def.SystemSub
	}
	cleanPathSlice := func(items []string) []string {
		if len(items) == 0 {
			return nil
		}
		seen := make(map[string]bool, len(items))
		cleaned := make([]string, 0, len(items))
		for _, r := range items {
			trimmed := strings.TrimSpace(r)
			if trimmed == "" {
				continue
			}
			norm := filepath.Clean(trimmed)
			k := norm
			if runtime.GOOS == "windows" {
				k = strings.ToLower(norm)
			}
			if !seen[k] {
				seen[k] = true
				cleaned = append(cleaned, norm)
			}
		}
		return cleaned
	}
	st.ScanRoots = cleanPathSlice(st.ScanRoots)
	st.PinnedRepos = cleanPathSlice(st.PinnedRepos)
	for i := range st.ProjectGroups {
		st.ProjectGroups[i].RepoPaths = cleanPathSlice(st.ProjectGroups[i].RepoPaths)
	}
	return st
}

// LoadWorkbenchUIState loads the last saved workbench geometry and UI preferences.
func LoadWorkbenchUIState() WorkbenchUIState {
	uiStateMu.Lock()
	defer uiStateMu.Unlock()
	st := defaultWorkbenchUIState()
	data, err := os.ReadFile(workbenchStateFilePath())
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return defaultWorkbenchUIState()
	}
	return normalizeWorkbenchUIState(st)
}

// SaveWorkbenchUIState writes persistent UI geometry and zoom preferences atomically.
func SaveWorkbenchUIState(st WorkbenchUIState) error {
	uiStateMu.Lock()
	defer uiStateMu.Unlock()
	st = normalizeWorkbenchUIState(st)
	path := workbenchStateFilePath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(dir, "workbench_state.*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		_ = tmpFile.Close()
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(data); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, 0644)
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}
