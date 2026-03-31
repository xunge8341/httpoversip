package appsupport

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func ExecutableDir() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			return wd
		}
		return "."
	}
	return filepath.Dir(exe)
}

func ResolveConfigPath(explicit string, defaultName string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return filepath.Abs(trimmed)
	}
	candidate := filepath.Join(ExecutableDir(), defaultName)
	if _, err := os.Stat(candidate); err == nil {
		return candidate, nil
	}
	return "", fmt.Errorf("default config not found: %s", candidate)
}

func EnsureDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func DefaultLogsDir() string {
	return filepath.Join(ExecutableDir(), "logs")
}

func DefaultLogFile(binaryName string, tag string) string {
	cleanName := sanitizeFileName(binaryName)
	cleanTag := sanitizeFileName(tag)
	if cleanName == "" {
		cleanName = "app"
	}
	if cleanTag == "" {
		return filepath.Join(DefaultLogsDir(), cleanName+".log")
	}
	return filepath.Join(DefaultLogsDir(), cleanName+"-"+cleanTag+".log")
}

func DefaultArtifactDir(binaryName string) string {
	cleanName := sanitizeFileName(binaryName)
	if cleanName == "" {
		cleanName = "app"
	}
	stamp := time.Now().Format("20060102_150405")
	return filepath.Join(DefaultLogsDir(), cleanName, stamp)
}

func OpenTeeLogFile(path string, std io.Writer) (io.Writer, io.Closer, error) {
	if err := EnsureDir(filepath.Dir(path)); err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, err
	}
	if std == nil {
		return file, file, nil
	}
	return io.MultiWriter(std, file), file, nil
}

func RoleTagFromPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	base := strings.TrimSpace(filepath.Base(filepath.Dir(abs)))
	if strings.EqualFold(base, "base") {
		base = strings.TrimSpace(filepath.Base(filepath.Dir(filepath.Dir(abs))))
	}
	if strings.EqualFold(strings.TrimSpace(filepath.Base(abs)), "bootstrap.json") && base != "" && base != "." && base != string(filepath.Separator) {
		return base
	}
	return ""
}

func sanitizeFileName(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimSuffix(value, filepath.Ext(value))
	replacer := strings.NewReplacer(
		" ", "-",
		"/", "-",
		"\\", "-",
		":", "-",
		"*", "-",
		"?", "-",
		"\"", "-",
		"<", "-",
		">", "-",
		"|", "-",
	)
	value = replacer.Replace(value)
	value = strings.Trim(value, "-._")
	return value
}
