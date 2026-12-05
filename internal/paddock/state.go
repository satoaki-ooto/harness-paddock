package paddock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type RoleMeta struct {
	Role    string `json:"role"`
	Purpose string `json:"purpose,omitempty"`
}

type State struct {
	ByPaneID    map[string]RoleMeta `json:"by_pane_id,omitempty"`
	ByAgentName map[string]RoleMeta `json:"by_agent_name,omitempty"`
}

func DefaultStatePath() string {
	if p := os.Getenv("PADDOCK_STATE_FILE"); p != "" {
		return p
	}
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "paddock", "state.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "paddock", "state.json")
}

func LoadState(path string) (State, error) {
	if path == "" {
		return State{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, fmt.Errorf("read state file %s: %w", path, err)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return State{}, fmt.Errorf("parse state file %s: %w", path, err)
	}
	return st, nil
}

func SaveState(path string, st State) error {
	if path == "" {
		return errors.New("state file path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state dir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(dir, path, data)
}

func SetRole(st *State, target string, meta RoleMeta) {
	if isPaneID(target) {
		if st.ByPaneID == nil {
			st.ByPaneID = make(map[string]RoleMeta)
		}
		st.ByPaneID[target] = meta
		return
	}
	if st.ByAgentName == nil {
		st.ByAgentName = make(map[string]RoleMeta)
	}
	st.ByAgentName[target] = meta
}

func UnsetRole(st *State, target string) bool {
	if _, ok := st.ByPaneID[target]; ok {
		delete(st.ByPaneID, target)
		return true
	}
	if _, ok := st.ByAgentName[target]; ok {
		delete(st.ByAgentName, target)
		return true
	}
	return false
}

func isPaneID(target string) bool {
	return strings.Contains(target, ":")
}

func writeFileAtomic(dir, path string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("replace state file %s: %w", path, err)
	}
	return nil
}
