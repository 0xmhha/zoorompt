// Package client implements the atomic AI Agent Client layer (AgentClientManager plus
// isolated ClaudeCodeClient, AntigravityClient, and CodexClient adapters) and safe
// read-only ClientConfigDir metadata inspection (~/.claude, ~/.gemini, ~/.codex).
package client

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
)

const maxInspectDirEntries = 256

// InspectClientHome performs a strictly read-only metadata inspection of a CLI agent
// client's global configuration home directory (e.g., ~/.claude, ~/.gemini, ~/.codex).
//
// Security guarantees (F-10, N-08, N-12):
//   - NEVER writes or mutates any file in the inspected directory.
//   - NEVER opens or reads any file contents (only checks os.Stat existence of explicitly
//     allow-listed instruction filenames).
//   - Counts entries only under explicitly allow-listed skill/plugin subdirectories with
//     a hard safety cap of 256 directory entries.
func InspectClientHome(
	configuredPath, defaultPath string,
	instructionFiles []string,
	skillSubdirs, pluginSubdirs []string,
) contracts.ClientHomeInspection {
	effective := strings.TrimSpace(configuredPath)
	if effective == "" {
		effective = strings.TrimSpace(defaultPath)
	}

	res := contracts.ClientHomeInspection{
		ConfiguredPath:   effective,
		InstructionFiles: []string{},
	}

	if effective == "" {
		res.StatusNote = "에이전트 설정 홈 경로가 지정되지 않았습니다"
		return res
	}

	resolved, err := config.ExpandUserPath(effective)
	if err != nil {
		res.StatusNote = fmt.Sprintf("경로를 해석할 수 없습니다 (%s)", effective)
		return res
	}
	res.ResolvedPath = resolved

	info, statErr := os.Stat(resolved)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			res.StatusNote = fmt.Sprintf("디렉터리가 존재하지 않습니다 (%s)", effective)
		} else {
			res.StatusNote = fmt.Sprintf("디렉터리에 접근할 수 없습니다 (%s)", effective)
		}
		return res
	}
	if !info.IsDir() {
		res.Exists = true
		res.StatusNote = fmt.Sprintf("디렉터리가 아닙니다 (%s)", effective)
		return res
	}
	res.Exists = true

	// Verify directory readability without surfacing or reading arbitrary root files (N-08).
	if !isDirReadable(resolved) {
		res.StatusNote = fmt.Sprintf("디렉터리를 읽을 수 없습니다 (%s)", effective)
		return res
	}
	res.Readable = true

	// Check ONLY allow-listed instruction filenames via os.Stat (zero file content reads).
	seenInst := make(map[string]struct{}, len(instructionFiles))
	for _, rawName := range instructionFiles {
		name := strings.TrimSpace(rawName)
		if !isSafeRelativeInspectPath(name) {
			continue
		}
		if _, dup := seenInst[name]; dup {
			continue
		}
		seenInst[name] = struct{}{}

		candidate := filepath.Join(resolved, filepath.FromSlash(name))
		fi, err := os.Stat(candidate)
		if err == nil && !fi.IsDir() {
			res.InstructionFiles = append(res.InstructionFiles, name)
		}
	}

	res.SkillsCount = countAllowlistedSubdirEntries(resolved, skillSubdirs, maxInspectDirEntries)
	res.PluginsCount = countAllowlistedSubdirEntries(resolved, pluginSubdirs, maxInspectDirEntries)
	res.StatusNote = formatClientHomeStatusNote(res.InstructionFiles, res.SkillsCount, res.PluginsCount)
	return res
}

func isDirReadable(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()

	// Read at most 1 entry purely to confirm directory read permission.
	_, err = f.ReadDir(1)
	return err == nil || errors.Is(err, io.EOF)
}

func isSafeRelativeInspectPath(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return false
	}
	cleaned := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return false
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if seg == ".." || seg == "" {
			return false
		}
	}
	return true
}

func countAllowlistedSubdirEntries(root string, subdirs []string, maxCap int) int {
	if maxCap <= 0 || len(subdirs) == 0 {
		return 0
	}
	seenDirs := make(map[string]struct{}, len(subdirs))
	total := 0
	for _, rawSub := range subdirs {
		if total >= maxCap {
			break
		}
		sub := strings.TrimSpace(rawSub)
		if !isSafeRelativeInspectPath(sub) {
			continue
		}
		normSub := filepath.ToSlash(filepath.Clean(filepath.FromSlash(sub)))
		if _, dup := seenDirs[normSub]; dup {
			continue
		}
		seenDirs[normSub] = struct{}{}

		targetDir := filepath.Join(root, filepath.FromSlash(normSub))
		f, err := os.Open(targetDir)
		if err != nil {
			continue
		}
		remaining := maxCap - total
		entries, readErr := f.ReadDir(remaining)
		_ = f.Close()
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "" || strings.HasPrefix(name, ".") {
				continue
			}
			total++
			if total >= maxCap {
				break
			}
		}
	}
	return total
}

func formatClientHomeStatusNote(instructionFiles []string, skillsCount, pluginsCount int) string {
	parts := make([]string, 0, 3)
	if len(instructionFiles) > 0 {
		parts = append(parts, strings.Join(instructionFiles, ", ")+" 감지됨")
	}
	if skillsCount > 0 {
		parts = append(parts, fmt.Sprintf("Skills %d", skillsCount))
	}
	if pluginsCount > 0 {
		parts = append(parts, fmt.Sprintf("Plugins %d", pluginsCount))
	}
	if len(parts) == 0 {
		return "설정 홈 확인됨 (감지된 지침/스킬 없음)"
	}
	return strings.Join(parts, " · ")
}
