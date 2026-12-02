package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// SourceFormat identifies the file format a workspace was opened from.
type SourceFormat string

const (
	// FormatV3 is the version 3 workbench workspace.
	FormatV3 SourceFormat = "workbench-v3"
	// FormatV2 is a legacy desktop workspace that must be migrated.
	FormatV2 SourceFormat = "workspace-v2"
	// FormatCLI is a legacy CLI request config that can be imported.
	FormatCLI SourceFormat = "cli-config"
)

// Diagnostic reports content that could not be converted or was reinterpreted.
type Diagnostic struct {
	Path    string
	Message string
}

// OpenedWorkspace is the result of opening a workspace file.
type OpenedWorkspace struct {
	Workspace      *Workspace
	Format         SourceFormat
	Path           string
	RequiresSaveAs bool
	Diagnostics    []Diagnostic
}

var replaceFile = os.Rename

// Open reads a v3 workspace, a legacy v2 workspace, or a legacy CLI config.
func Open(path string) (OpenedWorkspace, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return OpenedWorkspace{}, err
	}
	raw, err := decodeSingleDocument(data)
	if err != nil {
		return OpenedWorkspace{}, fmt.Errorf("invalid workspace: %w", err)
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return OpenedWorkspace{}, errors.New("unsupported workspace format")
	}

	if versionValue, ok := object["version"]; ok {
		number, ok := versionValue.(json.Number)
		if !ok {
			return OpenedWorkspace{}, errors.New("unsupported workspace version")
		}
		version, err := number.Int64()
		if err != nil {
			return OpenedWorkspace{}, errors.New("unsupported workspace version")
		}
		switch version {
		case Version:
			ws, err := decodeV3(data)
			if err != nil {
				return OpenedWorkspace{}, err
			}
			if err := ws.Validate(); err != nil {
				return OpenedWorkspace{}, fmt.Errorf("invalid workspace: %w", err)
			}
			return OpenedWorkspace{Workspace: ws, Format: FormatV3, Path: path}, nil
		case 2:
			ws, diagnostics, err := migrateV2(data, object)
			if err != nil {
				return OpenedWorkspace{}, err
			}
			if err := ws.Validate(); err != nil {
				return OpenedWorkspace{}, fmt.Errorf("invalid v2 workspace: %w", err)
			}
			return OpenedWorkspace{
				Workspace:      ws,
				Format:         FormatV2,
				Path:           path,
				RequiresSaveAs: true,
				Diagnostics:    diagnostics,
			}, nil
		default:
			return OpenedWorkspace{}, fmt.Errorf("unsupported workspace version %d", version)
		}
	}

	if _, ok := object["request"].(map[string]any); ok {
		ws, diagnostics, err := importCLI(data, object)
		if err != nil {
			return OpenedWorkspace{}, err
		}
		if err := ws.Validate(); err != nil {
			return OpenedWorkspace{}, fmt.Errorf("invalid CLI config: %w", err)
		}
		return OpenedWorkspace{
			Workspace:      ws,
			Format:         FormatCLI,
			Path:           path,
			RequiresSaveAs: true,
			Diagnostics:    diagnostics,
		}, nil
	}

	return OpenedWorkspace{}, errors.New("unsupported workspace format")
}

// Save writes the workspace back to the path it was opened from.
func Save(opened OpenedWorkspace) error {
	if opened.Workspace == nil {
		return errors.New("no workspace to save")
	}
	if opened.RequiresSaveAs {
		return errors.New("legacy source is read-only; save as a new workspace")
	}
	if opened.Path == "" {
		return errors.New("workspace path is empty")
	}
	return writeWorkspace(opened.Path, opened.Workspace)
}

// SaveAs writes the workspace to a new path.
func SaveAs(opened OpenedWorkspace, dst string) error {
	if opened.Workspace == nil {
		return errors.New("no workspace to save")
	}
	if dst == "" {
		return errors.New("destination path is empty")
	}
	if opened.Path != "" && sameFilePath(opened.Path, dst) {
		return errors.New("destination refers to the source workspace")
	}
	return writeWorkspace(dst, opened.Workspace)
}

func validatePersistable(ws *Workspace) error {
	for i := range ws.Requests {
		if err := validateURLCredentials(ws.Requests[i].URL, ws.Requests[i].Query); err != nil {
			return fmt.Errorf("requests[%d]: %w", i, err)
		}
		if err := validateHeaderPersistence(ws.Requests[i].Headers, fmt.Sprintf("requests[%d].headers", i)); err != nil {
			return err
		}
	}
	for i := range ws.Environments {
		if err := validateURLCredentials(ws.Environments[i].BaseURL, nil); err != nil {
			return fmt.Errorf("environments[%d]: %w", i, err)
		}
	}
	for i := range ws.LoadPlans {
		for j := range ws.LoadPlans[i].Users {
			path := fmt.Sprintf("loadPlans[%d].users[%d].headers", i, j)
			if err := validateHeaderPersistence(ws.LoadPlans[i].Users[j].Headers, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateURLCredentials(raw string, query []QueryParam) error {
	if strings.TrimSpace(raw) != "" {
		if parsed, err := url.Parse(raw); err == nil {
			if parsed.User != nil {
				return fmt.Errorf("%w: user information", ErrSensitiveURL)
			}
			for key := range parsed.Query() {
				if isSensitiveQueryKey(key) {
					return fmt.Errorf("%w: query %q", ErrSensitiveURL, key)
				}
			}
		}
	}
	for _, parameter := range query {
		if isSensitiveQueryKey(parameter.Name) {
			return fmt.Errorf("%w: query %q", ErrSensitiveURL, parameter.Name)
		}
	}
	return nil
}

func validateHeaderPersistence(headers []Header, path string) error {
	for i, header := range headers {
		if header.Value != "" && header.Credential != "" {
			return fmt.Errorf("%w: %s[%d] %q has both a value and a credential", ErrInvalidHeader, path, i, header.Name)
		}
		if header.Credential != "" || header.Value == "" {
			continue
		}
		if isSensitiveHeaderName(header.Name) {
			return fmt.Errorf("%w: %s[%d] %q", ErrSensitiveHeader, path, i, header.Name)
		}
	}
	return nil
}

func isSensitiveHeaderName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "token":
		return true
	}
	return false
}

func decodeSingleDocument(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("empty document")
		}
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing document")
	}
	return raw, nil
}

func decodeV3(data []byte) (*Workspace, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var ws Workspace
	if err := decoder.Decode(&ws); err != nil {
		return nil, fmt.Errorf("invalid workspace: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid workspace: trailing document")
	}
	if ws.Version != Version {
		return nil, fmt.Errorf("unsupported workspace version %d", ws.Version)
	}
	ensureCollections(&ws)
	return &ws, nil
}

func ensureCollections(ws *Workspace) {
	if ws.Requests == nil {
		ws.Requests = []Request{}
	}
	if ws.RequestGroups == nil {
		ws.RequestGroups = []RequestGroup{}
	}
	if ws.Environments == nil {
		ws.Environments = []Environment{}
	}
	if ws.LoadGroups == nil {
		ws.LoadGroups = []LoadGroup{}
	}
	if ws.LoadPlans == nil {
		ws.LoadPlans = []LoadPlan{}
	}
}

func writeWorkspace(path string, ws *Workspace) error {
	if err := validatePersistable(ws); err != nil {
		return err
	}
	if err := ws.Validate(); err != nil {
		return fmt.Errorf("invalid workspace: %w", err)
	}
	snapshot := *ws
	snapshot.Version = Version
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return fmt.Errorf("encode workspace: %w", err)
	}
	data = append(data, '\n')

	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary workspace: %w", err)
	}
	tempName := temp.Name()
	cleanup := func() {
		temp.Close()
		os.Remove(tempName)
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temporary workspace: %w", err)
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary workspace: %w", err)
	}
	if err := temp.Close(); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("close temporary workspace: %w", err)
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("set workspace permissions: %w", err)
	}
	if err := replaceFile(tempName, path); err != nil {
		os.Remove(tempName)
		return fmt.Errorf("replace workspace: %w", err)
	}
	return nil
}

func sameFilePath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA == nil && errB == nil {
		if runtime.GOOS == "windows" {
			if strings.EqualFold(absA, absB) {
				return true
			}
		} else if absA == absB {
			return true
		}
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	if errA == nil && errB == nil && os.SameFile(infoA, infoB) {
		return true
	}
	return false
}
