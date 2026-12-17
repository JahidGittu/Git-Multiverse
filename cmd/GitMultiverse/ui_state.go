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

// WorkbenchUIState stores persistent VS Code-style window dimensions, zoom level,
// panel visibility, and last active context so reopening restores the workspace seamlessly.
type WorkbenchUIState struct {
	WindowWidth  int      `json:"windowWidth"`
	WindowHeight int      `json:"windowHeight"`
	Maximized    bool     `json:"maximized"`
	ZoomLevel    float64  `json:"zoomLevel"`
	Theme        string   `json:"theme"`
	ExplorerOpen bool     `json:"explorerOpen"`
	OutputOpen   bool     `json:"outputOpen"`
	ActiveTab    string   `json:"activeTab"`
	ActiveRepo   string   `json:"activeRepo"`
	AccountsSub  string   `json:"accountsSub"`
	ReposSub     string   `json:"reposSub"`
	SystemSub    string   `json:"systemSub"`
	ScanRoots    []string `json:"scanRoots,omitempty"`
}

func defaultWorkbenchUIState() WorkbenchUIState {
	return WorkbenchUIState{
		WindowWidth:  1240,
		WindowHeight: 800,
		Maximized:    false,
		ZoomLevel:    1.0,
		Theme:        "dark",
		ExplorerOpen: true,
		OutputOpen:   false,
		ActiveTab:    "overview",
		AccountsSub:  "profiles",
		ReposSub:     "clone",
		SystemSub:    "general",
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
	if st.Theme != "light" {
		st.Theme = "dark"
	}
	switch st.ActiveTab {
	case "overview", "workspace", "accounts", "devices", "repos", "rules", "guard", "system":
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
	if len(st.ScanRoots) > 0 {
		seen := make(map[string]bool, len(st.ScanRoots))
		cleaned := make([]string, 0, len(st.ScanRoots))
		for _, r := range st.ScanRoots {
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
		st.ScanRoots = cleaned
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
