package services

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ValidateSafeDirectoryPath checks that targetDir is not empty, a symlink escape,
// a filesystem/drive root, user $HOME, OS system dir, or primary Desktop/Documents/OneDrive root.
// Use allowHomeSubdir=false when targeting destructive folder mutations (e.g., Moving .git or uninstall root).
func ValidateSafeDirectoryPath(rawDir string) (string, error) {
	absDir, err := expandHomePath(rawDir)
	if err != nil {
		return "", err
	}

	resolved := absDir
	if r, rErr := filepath.EvalSymlinks(absDir); rErr == nil && r != "" {
		resolved = r
	} else if parent := filepath.Dir(absDir); parent != "" {
		if info, lErr := os.Lstat(absDir); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing symlink target path: %s", absDir)
		}
		if rp, pErr := filepath.EvalSymlinks(parent); pErr == nil && rp != "" {
			resolved = filepath.Join(rp, filepath.Base(absDir))
		}
	}
	clean := filepath.Clean(resolved)
	slash := strings.TrimSuffix(filepath.ToSlash(clean), "/")
	if slash == "" {
		return "", fmt.Errorf("refusing filesystem root path")
	}

	// Reject filesystem roots (/, C:\, //server/share)
	vol := filepath.VolumeName(clean)
	withoutVol := strings.TrimPrefix(clean, vol)
	if withoutVol == "" || withoutVol == string(os.PathSeparator) || withoutVol == "/" {
		return "", fmt.Errorf("refusing drive or filesystem root: %s", clean)
	}
	if strings.HasPrefix(filepath.ToSlash(rawDir), "//") || strings.HasPrefix(rawDir, `\\`) {
		parts := strings.Split(strings.TrimPrefix(filepath.ToSlash(clean), "//"), "/")
		if len(parts) <= 2 {
			return "", fmt.Errorf("refusing network UNC root path: %s", clean)
		}
	}

	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		cleanHome := filepath.Clean(home)
		if resolvedHome, rErr := filepath.EvalSymlinks(cleanHome); rErr == nil {
			cleanHome = resolvedHome
		}
		if pathsEqualOS(clean, cleanHome) {
			return "", fmt.Errorf("refusing user home directory: %s", clean)
		}
		protectedSubs := []string{"Desktop", "Documents", "Downloads", "OneDrive"}
		for _, sub := range protectedSubs {
			subPath := filepath.Join(cleanHome, sub)
			if pathsEqualOS(clean, subPath) {
				return "", fmt.Errorf("refusing protected user folder root: %s", clean)
			}
		}
		for _, envKey := range []string{"OneDrive", "OneDriveCommercial", "OneDriveConsumer"} {
			if od := strings.TrimSpace(os.Getenv(envKey)); od != "" {
				cleanOD := filepath.Clean(od)
				if pathsEqualOS(clean, cleanOD) || pathsEqualOS(clean, filepath.Join(cleanOD, "Desktop")) || pathsEqualOS(clean, filepath.Join(cleanOD, "Documents")) {
					return "", fmt.Errorf("refusing OneDrive root folder: %s", clean)
				}
			}
		}
	}

	if runtime.GOOS == "windows" {
		low := strings.ToLower(filepath.ToSlash(clean))
		winDir := strings.ToLower(filepath.ToSlash(filepath.Clean(os.Getenv("SystemRoot"))))
		if winDir == "" {
			winDir = "c:/windows"
		}
		pf := strings.ToLower(filepath.ToSlash(filepath.Clean(os.Getenv("ProgramFiles"))))
		pf86 := strings.ToLower(filepath.ToSlash(filepath.Clean(os.Getenv("ProgramFiles(x86)"))))
		for _, sysRoot := range []string{winDir, pf, pf86} {
			if sysRoot != "" && (low == sysRoot || (sysRoot == winDir && strings.HasPrefix(low, sysRoot+"/"))) {
				return "", fmt.Errorf("refusing Windows system directory: %s", clean)
			}
		}
	} else {
		for _, sysRoot := range []string{"/bin", "/sbin", "/usr", "/etc", "/var", "/lib", "/System", "/Applications", "/Library"} {
			if clean == sysRoot {
				return "", fmt.Errorf("refusing system directory: %s", clean)
			}
		}
	}

	return clean, nil
}

func pathsEqualOS(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// POSIXSingleQuote escapes a string safely inside POSIX single quotes for core.sshCommand.
func POSIXSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ValidateSimpleIdentifier enforces strict safe identifiers for git config values and slugs.
func ValidateSimpleIdentifier(s string) bool {
	if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, ".") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return !strings.Contains(s, "..")
}

// EscapeGitConfigValue formats a Git config value safely for profile files.
func EscapeGitConfigValue(val string) string {
	val = strings.ReplaceAll(val, "\r", "")
	val = strings.ReplaceAll(val, "\n", "")
	val = strings.ReplaceAll(val, "\x00", "")
	needsQuote := val == "" ||
		strings.HasPrefix(val, " ") || strings.HasSuffix(val, " ") ||
		strings.HasPrefix(val, "\t") || strings.HasSuffix(val, "\t") ||
		strings.ContainsAny(val, `#;"\`)
	if !needsQuote {
		return val
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(val); i++ {
		switch val[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(val[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}
