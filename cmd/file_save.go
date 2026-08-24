package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

const defaultSaveMaxBytes int64 = 100 * 1024 * 1024

type saveTarget struct {
	Path           string
	Exists         bool
	ExistingSHA256 string
}

type saveIntent struct {
	Path           string
	Directory      bool
	Exists         bool
	ExistingSHA256 string
}

func prepareSaveIntent(output string, mkdir, overwrite bool) (saveIntent, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return saveIntent{}, errors.New("--output is required")
	}
	if output == "-" {
		if mkdir || overwrite {
			return saveIntent{}, errors.New("--mkdir and --overwrite cannot be used with stdout")
		}
		return saveIntent{Path: "-"}, nil
	}

	path, err := filepath.Abs(output)
	if err != nil {
		return saveIntent{}, fmt.Errorf("resolve output path: %w", err)
	}
	directoryHint := strings.HasSuffix(output, "/") || strings.HasSuffix(output, "\\")
	info, statErr := os.Lstat(path)
	if statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return saveIntent{}, fmt.Errorf("refusing symbolic-link output: %s", path)
		}
		if info.IsDir() {
			if overwrite {
				return saveIntent{}, errors.New("--overwrite requires an exact file path, not a directory")
			}
			resolved, resolveErr := filepath.EvalSymlinks(path)
			if resolveErr != nil {
				return saveIntent{}, fmt.Errorf("resolve output directory: %w", resolveErr)
			}
			return saveIntent{Path: filepath.Clean(resolved), Directory: true}, nil
		}
		if !info.Mode().IsRegular() {
			return saveIntent{}, fmt.Errorf("output is not a regular file: %s", path)
		}
		if !overwrite {
			return saveIntent{}, fmt.Errorf("output already exists: %s (pass --overwrite to request replacement)", path)
		}
		path, err = resolveExistingParent(path)
		if err != nil {
			return saveIntent{}, err
		}
		hash, err := hashFile(path)
		if err != nil {
			return saveIntent{}, err
		}
		return saveIntent{Path: filepath.Clean(path), Exists: true, ExistingSHA256: hash}, nil
	}
	if !os.IsNotExist(statErr) {
		return saveIntent{}, fmt.Errorf("inspect output path: %w", statErr)
	}

	if directoryHint {
		if overwrite {
			return saveIntent{}, errors.New("--overwrite requires an exact file path, not a directory")
		}
		placeholder, resolveErr := resolveExistingParent(filepath.Join(path, ".mailsplice-intent"))
		if resolveErr != nil {
			return saveIntent{}, resolveErr
		}
		path = filepath.Dir(placeholder)
		if !mkdir {
			return saveIntent{}, fmt.Errorf("output directory is unavailable (use --mkdir): %s", path)
		}
		return saveIntent{Path: filepath.Clean(path), Directory: true}, nil
	}

	path, err = resolveExistingParent(path)
	if err != nil {
		return saveIntent{}, err
	}
	if !mkdir {
		if parentInfo, parentErr := os.Stat(filepath.Dir(path)); parentErr != nil || !parentInfo.IsDir() {
			if parentErr == nil {
				parentErr = errors.New("parent is not a directory")
			}
			return saveIntent{}, fmt.Errorf("output directory is unavailable (use --mkdir): %w", parentErr)
		}
	}
	return saveIntent{Path: filepath.Clean(path)}, nil
}

func finalizeSaveTarget(intent saveIntent, suggestedFilename string) (saveTarget, error) {
	if intent.Path == "-" {
		return saveTarget{Path: "-"}, nil
	}
	output := intent.Path
	if intent.Directory {
		output += string(os.PathSeparator)
	}
	target, err := prepareSaveTarget(output, suggestedFilename)
	if err != nil {
		return saveTarget{}, err
	}
	if intent.Directory {
		if !sameCleanPath(filepath.Dir(target.Path), intent.Path) {
			return saveTarget{}, errors.New("resolved destination escaped the authorized output directory")
		}
	} else if !sameCleanPath(target.Path, intent.Path) {
		return saveTarget{}, errors.New("resolved destination changed after authorization")
	}
	if intent.Exists != target.Exists {
		if intent.Exists {
			return saveTarget{}, errors.New("output disappeared after authorization; refusing overwrite")
		}
		return saveTarget{}, errors.New("output appeared after authorization; refusing write")
	}
	if intent.Exists && (intent.ExistingSHA256 == "" || target.ExistingSHA256 != intent.ExistingSHA256) {
		return saveTarget{}, errors.New("output changed after authorization; refusing overwrite")
	}
	target.ExistingSHA256 = intent.ExistingSHA256
	return target, nil
}

func prepareSaveTarget(output, suggestedFilename string) (saveTarget, error) {
	output = strings.TrimSpace(output)
	if output == "" {
		return saveTarget{}, errors.New("--output is required")
	}
	if output == "-" {
		return saveTarget{Path: "-"}, nil
	}

	path, err := filepath.Abs(output)
	if err != nil {
		return saveTarget{}, fmt.Errorf("resolve output path: %w", err)
	}
	directoryHint := strings.HasSuffix(output, "/") || strings.HasSuffix(output, "\\")
	info, statErr := os.Lstat(path)
	if statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return saveTarget{}, fmt.Errorf("refusing symbolic-link output: %s", path)
		}
		if info.IsDir() {
			path = filepath.Join(path, sanitizeAttachmentFilename(suggestedFilename))
		}
	} else if !os.IsNotExist(statErr) {
		return saveTarget{}, fmt.Errorf("inspect output path: %w", statErr)
	} else if directoryHint {
		path = filepath.Join(path, sanitizeAttachmentFilename(suggestedFilename))
	}

	path, err = resolveExistingParent(path)
	if err != nil {
		return saveTarget{}, err
	}

	target := saveTarget{Path: filepath.Clean(path)}
	info, err = os.Lstat(target.Path)
	switch {
	case err == nil:
		if info.Mode()&os.ModeSymlink != 0 {
			return saveTarget{}, fmt.Errorf("refusing symbolic-link output: %s", target.Path)
		}
		if !info.Mode().IsRegular() {
			return saveTarget{}, fmt.Errorf("output is not a regular file: %s", target.Path)
		}
		target.Exists = true
		target.ExistingSHA256, err = hashFile(target.Path)
		if err != nil {
			return saveTarget{}, err
		}
	case os.IsNotExist(err):
	case err != nil:
		return saveTarget{}, fmt.Errorf("inspect output file: %w", err)
	}
	return target, nil
}

func saveBytes(target saveTarget, data []byte, mkdir, overwrite bool) error {
	if target.Path == "-" {
		return errors.New("stdout is not a filesystem target")
	}
	parent := filepath.Dir(target.Path)
	if mkdir {
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return fmt.Errorf("create output directory: %w", err)
		}
	} else if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		if err == nil {
			err = errors.New("parent is not a directory")
		}
		return fmt.Errorf("output directory is unavailable (use --mkdir): %w", err)
	}
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return fmt.Errorf("resolve output directory before write: %w", err)
	}
	if !sameCleanPath(resolvedParent, parent) {
		return errors.New("output directory changed after authorization; refusing write")
	}

	current, err := os.Lstat(target.Path)
	if err == nil {
		if current.Mode()&os.ModeSymlink != 0 || !current.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular output: %s", target.Path)
		}
		if !overwrite {
			return fmt.Errorf("output already exists: %s (pass --overwrite to replace it)", target.Path)
		}
		currentHash, hashErr := hashFile(target.Path)
		if hashErr != nil {
			return hashErr
		}
		if target.ExistingSHA256 == "" || currentHash != target.ExistingSHA256 {
			return errors.New("output changed after authorization; refusing overwrite")
		}
		return replaceWithTemp(target.Path, data)
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("inspect output before write: %w", err)
	}
	if target.Exists {
		return errors.New("output disappeared after authorization; refusing overwrite")
	}

	file, err := os.OpenFile(target.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create output file: %w", err)
	}
	complete := false
	defer func() {
		_ = file.Close()
		if !complete {
			_ = os.Remove(target.Path)
		}
	}()
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write output file: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync output file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close output file: %w", err)
	}
	complete = true
	return nil
}

func resolveExistingParent(path string) (string, error) {
	parent := filepath.Dir(path)
	missing := make([]string, 0)
	for {
		_, err := os.Lstat(parent)
		if err == nil {
			resolved, resolveErr := filepath.EvalSymlinks(parent)
			if resolveErr != nil {
				return "", fmt.Errorf("resolve output parent: %w", resolveErr)
			}
			info, statErr := os.Stat(resolved)
			if statErr != nil {
				return "", fmt.Errorf("inspect resolved output parent: %w", statErr)
			}
			if !info.IsDir() {
				return "", fmt.Errorf("output parent is not a directory: %s", resolved)
			}
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			return filepath.Join(resolved, filepath.Base(path)), nil
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("inspect output parent: %w", err)
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", fmt.Errorf("no existing output ancestor for %s", path)
		}
		missing = append(missing, filepath.Base(parent))
		parent = next
	}
}

func sameCleanPath(left, right string) bool {
	left = filepath.Clean(left)
	right = filepath.Clean(right)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func replaceWithTemp(target string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".mailsplice-save-*")
	if err != nil {
		return fmt.Errorf("create temporary output: %w", err)
	}
	tempPath := file.Name()
	defer os.Remove(tempPath) //nolint:errcheck
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return fmt.Errorf("protect temporary output: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("write temporary output: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync temporary output: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close temporary output: %w", err)
	}
	if err := replaceFile(tempPath, target); err != nil {
		return fmt.Errorf("replace output file: %w", err)
	}
	return nil
}

func validateSaveSize(data []byte, maxBytes int64) error {
	if maxBytes < 0 {
		return errors.New("--max-bytes cannot be negative")
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return fmt.Errorf("payload is %d bytes, exceeding --max-bytes %d", len(data), maxBytes)
	}
	return nil
}

func hashBytes(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open existing output for fingerprint: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("fingerprint existing output: %w", err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func suggestedAttachmentFilename(filename, partID, contentType string) string {
	if strings.TrimSpace(filename) != "" {
		return sanitizeAttachmentFilename(filename)
	}
	name := "attachment-" + strings.TrimSpace(partID)
	if extensions, err := mime.ExtensionsByType(strings.TrimSpace(contentType)); err == nil && len(extensions) > 0 {
		name += extensions[0]
	}
	return sanitizeAttachmentFilename(name)
}

func sanitizeAttachmentFilename(value string) string {
	value = strings.ReplaceAll(value, "\\", "/")
	value = filepath.Base(value)
	var builder strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\\|?*`, r) {
			builder.WriteRune('_')
			continue
		}
		builder.WriteRune(r)
	}
	value = strings.TrimRight(strings.TrimSpace(builder.String()), ". ")
	if value == "" || value == "." {
		value = "attachment"
	}
	base := strings.ToUpper(strings.TrimSuffix(value, filepath.Ext(value)))
	reserved := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true}
	for i := 1; i <= 9; i++ {
		reserved[fmt.Sprintf("COM%d", i)] = true
		reserved[fmt.Sprintf("LPT%d", i)] = true
	}
	if reserved[base] {
		value = "_" + value
	}
	if runes := []rune(value); len(runes) > 180 {
		extension := filepath.Ext(value)
		extensionRunes := []rune(extension)
		limit := 180 - len(extensionRunes)
		if limit < 1 {
			value = string(runes[:180])
		} else {
			stemRunes := []rune(strings.TrimSuffix(value, extension))
			if len(stemRunes) > limit {
				stemRunes = stemRunes[:limit]
			}
			value = string(stemRunes) + extension
		}
	}
	return value
}
