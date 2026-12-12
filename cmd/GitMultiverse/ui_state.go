package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// WorkbenchUIState stores persistent VS Code-style window dimensions, zoom level,
// panel visibility, and last active context so reopening restores the workspace seamlessly.
type WorkbenchUIState struct {
	WindowWidth  int     `json:"windowWidth"`
	WindowHeight int     `json:"windowHeight"`
	Maximized    bool    `json:"maximized"`
	ZoomLevel    float64 `json:"zoomLevel"`
	Theme        string  `json:"theme"`
	ExplorerOpen bool    `json:"explorerOpen"`
	OutputOpen   bool    `json:"outputOpen"`
	ActiveTab    string  `json:"activeTab"`
	ActiveRepo   string  `json:"activeRepo"`
	AccountsSub  string  `json:"accountsSub"`
	ReposSub     string  `json:"reposSub"`
	SystemSub    string  `json:"systemSub"`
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
	case "overview", "workspace", "accounts", "repos", "rules", "guard", "system":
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
	return st
}

// LoadWorkbenchUIState loads the last saved workbench geometry and UI preferences.
func LoadWorkbenchUIState() WorkbenchUIState {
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
	st = normalizeWorkbenchUIState(st)
	path := workbenchStateFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
