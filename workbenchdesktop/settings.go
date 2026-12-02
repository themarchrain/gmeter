package workbenchdesktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// MemoryModeSettings keeps the selected mode in memory for tests.
type MemoryModeSettings struct {
	mu         sync.Mutex
	mode       Mode
	backendErr error
}

// NewMemoryModeSettings returns settings that start in API debug mode.
func NewMemoryModeSettings() *MemoryModeSettings {
	return &MemoryModeSettings{mode: ModeAPI}
}

// LoadMode returns the saved mode.
func (s *MemoryModeSettings) LoadMode() (Mode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backendErr != nil {
		return "", s.backendErr
	}
	if s.mode == "" {
		return ModeAPI, nil
	}
	return s.mode, nil
}

// SaveMode remembers the selected mode.
func (s *MemoryModeSettings) SaveMode(mode Mode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backendErr != nil {
		return s.backendErr
	}
	if mode != ModeAPI && mode != ModeLoad {
		return errors.New("unsupported desktop mode")
	}
	s.mode = mode
	return nil
}

// FailWith makes the settings backend return err.
func (s *MemoryModeSettings) FailWith(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.backendErr = err
}

type fileModeSettings struct {
	path string
}

type settingsDocument struct {
	Mode Mode `json:"mode"`
}

// OpenFileModeSettings loads the desktop mode from a JSON settings file.
func OpenFileModeSettings(path string) (ModeSettings, error) {
	settings := &fileModeSettings{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return nil, err
	}
	var document settingsDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if document.Mode != "" && document.Mode != ModeAPI && document.Mode != ModeLoad {
		return nil, errors.New("unsupported desktop mode in settings")
	}
	return settings, nil
}

func (s *fileModeSettings) LoadMode() (Mode, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return ModeAPI, nil
	}
	if err != nil {
		return "", err
	}
	var document settingsDocument
	if err := json.Unmarshal(data, &document); err != nil {
		return "", err
	}
	if document.Mode == "" {
		return ModeAPI, nil
	}
	return document.Mode, nil
}

func (s *fileModeSettings) SaveMode(mode Mode) error {
	if mode != ModeAPI && mode != ModeLoad {
		return errors.New("unsupported desktop mode")
	}
	data, err := json.Marshal(settingsDocument{Mode: mode})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".settings-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}

func defaultSettingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "gmeter", "desktop-settings.json"), nil
}
