package appdata

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
)

// Source describes one app-owned legacy directory. Destination must be the
// portable appdata directory or its cache, logs, or tmp child. Name is a unique
// directory name used for conflicts in appdata/legacy/Name. Capture paths before
// changing process environment variables; migrate while legacy writers are stopped.
type Source struct {
	Name        string
	Path        string
	Destination string
}

type entry struct {
	Path string
	Mode fs.FileMode
	Hash [sha256.Size]byte
}

type migration struct {
	Source
	root, prefix string
	files        []entry
	targets      map[string]string
	fingerprint  string
	reader       *os.Root
}

// Migrate copies and verifies every source before removing any legacy files.
// Missing sources are ignored. Duplicate paths with the same destination are
// migrated once, which also covers platforms sharing config and cache bases.
// Existing differing files are retained and legacy versions go to appdata/legacy.
// Only directories wholly owned by the application may be supplied as sources.
func Migrate(sources []Source) error {
	plans, err := prepare(sources)
	if err != nil {
		return err
	}
	defer func() {
		for _, p := range plans {
			if p.reader != nil {
				p.reader.Close()
			}
		}
	}()
	for _, p := range plans {
		p.reader, err = os.OpenRoot(p.Path)
		if err != nil {
			return err
		}
		p.files, err = inventory(p.reader)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", p.Path, err)
		}
		h := sha256.New()
		for _, e := range p.files {
			fmt.Fprintf(h, "%q %o %x\n", e.Path, e.Mode, e.Hash)
		}
		p.fingerprint = fmt.Sprintf("%x", h.Sum(nil))
	}
	for _, p := range plans {
		if err := p.copy(); err != nil {
			return fmt.Errorf("copy %s: %w", p.Path, err)
		}
	}
	for _, p := range plans {
		if err := p.verify(); err != nil {
			return fmt.Errorf("verify %s: %w", p.Path, err)
		}
	}
	for _, p := range plans {
		if err := p.cleanup(); err != nil {
			errs := []error{fmt.Errorf("clean up %s: %w", p.Path, err)}
			for _, original := range plans {
				if restoreErr := original.restore(); restoreErr != nil {
					errs = append(errs, fmt.Errorf("restore %s from %s: %w", original.Path, original.root, restoreErr))
				}
			}
			return errors.Join(errs...)
		}
	}
	return nil
}

func prepare(sources []Source) ([]*migration, error) {
	var plans []*migration
	for _, s := range sources {
		if s.Name == "" || s.Name == "." || s.Name == ".." || strings.ContainsAny(s.Name, "/\\:") {
			return nil, fmt.Errorf("invalid migration name %q", s.Name)
		}
		if !filepath.IsAbs(s.Path) || !filepath.IsAbs(s.Destination) {
			return nil, fmt.Errorf("migration paths must be absolute")
		}
		s.Path, s.Destination = filepath.Clean(s.Path), filepath.Clean(s.Destination)
		root := s.Destination
		prefix := "."
		switch filepath.Base(root) {
		case "cache", "logs", "tmp":
			prefix = filepath.Base(root)
			root = filepath.Dir(root)
		}
		if filepath.Base(root) != "appdata" {
			return nil, fmt.Errorf("destination must be appdata or its cache, logs, or tmp child: %s", s.Destination)
		}
		var err error
		s.Path, err = canonical(s.Path)
		if err != nil {
			return nil, err
		}
		root, err = canonical(root)
		if err != nil {
			return nil, err
		}
		s.Destination = filepath.Join(root, prefix)
		if overlaps(s.Path, root) || filepath.Dir(s.Path) == s.Path {
			return nil, fmt.Errorf("overlapping or unbounded migration path: %s", s.Path)
		}
		duplicate := false
		for _, p := range plans {
			if samePath(p.Path, s.Path) && samePath(p.Destination, s.Destination) {
				duplicate = true
				break
			}
			if overlaps(p.Path, s.Path) || samePath(p.Name, s.Name) || !samePath(p.root, root) {
				return nil, fmt.Errorf("ambiguous or overlapping migration sources: %s", s.Path)
			}
		}
		if duplicate {
			continue
		}
		info, err := os.Lstat(s.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || unsafeLink(info) {
			return nil, fmt.Errorf("legacy source is not a plain directory: %s", s.Path)
		}
		plans = append(plans, &migration{Source: s, root: root, prefix: prefix, targets: make(map[string]string)})
	}
	return plans, nil
}

// Resolve ancestors but reject a link at the supplied boundary itself.
func canonical(path string) (string, error) {
	info, err := os.Lstat(path)
	if err == nil && unsafeLink(info) {
		return "", fmt.Errorf("migration boundary is a link: %s", path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if filepath.Dir(path) == path {
		return path, nil
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		parent, err = canonical(filepath.Dir(path))
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func overlaps(a, b string) bool {
	// File identity also catches case aliases on macOS and Windows short paths.
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		ancestor, err := os.Stat(pair[0])
		if err != nil {
			continue
		}
		for path := pair[1]; ; path = filepath.Dir(path) {
			info, err := os.Stat(path)
			if err == nil && os.SameFile(ancestor, info) {
				return true
			}
			if filepath.Dir(path) == path {
				break
			}
		}
	}
	if runtime.GOOS == "windows" {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	return a == b || strings.HasPrefix(a, b+string(filepath.Separator)) || strings.HasPrefix(b, a+string(filepath.Separator))
}

func inventory(root *os.Root) ([]entry, error) {
	var entries []entry
	err := fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := root.Lstat(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		if unsafeLink(info) || (!info.IsDir() && !info.Mode().IsRegular()) {
			return fmt.Errorf("unsupported legacy entry: %s", path)
		}
		e := entry{Path: filepath.FromSlash(path), Mode: info.Mode()}
		if info.Mode().IsRegular() {
			e.Hash, err = digest(root, e.Path)
			if err != nil {
				return err
			}
		}
		entries = append(entries, e)
		return nil
	})
	return entries, err
}

func digest(root *os.Root, path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := root.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func (p *migration) copy() error {
	if info, err := os.Lstat(p.root); err == nil && unsafeLink(info) {
		return fmt.Errorf("portable root is a link: %s", p.root)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(p.root, 0700); err != nil {
		return err
	}
	dst, err := os.OpenRoot(p.root)
	if err != nil {
		return err
	}
	defer dst.Close()
	for _, e := range p.files {
		candidates := []string{
			filepath.Join(p.prefix, e.Path),
			filepath.Join("legacy", p.Name, e.Path),
			filepath.Join("legacy", p.Name, ".versions", p.fingerprint, e.Path),
		}
		var target string
		for _, candidate := range candidates {
			ok, err := available(dst, candidate, e)
			if err != nil {
				return err
			}
			if ok {
				target = candidate
				break
			}
		}
		if target == "" {
			return fmt.Errorf("all migration destinations conflict: %s", e.Path)
		}
		if e.Mode.IsDir() {
			if err := dst.MkdirAll(target, 0700); err != nil {
				return err
			}
		} else if err := copyFile(p.reader, e.Path, dst, target, e); err != nil {
			return err
		}
		p.targets[e.Path] = target
	}
	return nil
}

// Check every existing component so a destination link never redirects writes.
func available(root *os.Root, path string, e entry) (bool, error) {
	parts := strings.Split(path, string(filepath.Separator))
	for i := range parts {
		part := filepath.Join(parts[:i+1]...)
		info, err := root.Lstat(part)
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if unsafeLink(info) {
			return false, fmt.Errorf("destination contains a link: %s", part)
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return false, nil
			}
			continue
		}
		if e.Mode.IsDir() {
			return info.IsDir(), nil
		}
		if !info.Mode().IsRegular() {
			return false, nil
		}
		hash, err := digest(root, path)
		return hash == e.Hash, err
	}
	return false, nil
}

func copyFile(src *os.Root, source string, dst *os.Root, target string, e entry) (err error) {
	if _, err := dst.Lstat(target); err == nil {
		return nil // available already verified the existing file's content.
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := dst.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	input, err := src.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := dst.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, e.Mode.Perm())
	if err != nil {
		return err
	}
	defer func() {
		closeErr := output.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			dst.Remove(target)
		}
	}()
	if _, err = io.Copy(output, input); err != nil {
		return err
	}
	return output.Sync()
}

func (p *migration) verify() error {
	actual, err := inventory(p.reader)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, p.files) {
		return fmt.Errorf("legacy tree changed during migration")
	}
	dst, err := os.OpenRoot(p.root)
	if err != nil {
		return err
	}
	defer dst.Close()
	for _, e := range p.files {
		ok, err := available(dst, p.targets[e.Path], e)
		if err != nil {
			return err
		}
		info, statErr := dst.Lstat(p.targets[e.Path])
		if statErr != nil {
			return statErr
		}
		if !ok || info.IsDir() != e.Mode.IsDir() {
			return fmt.Errorf("copied data differs: %s", e.Path)
		}
	}
	return nil
}

func (p *migration) cleanup() error {
	for i := len(p.files) - 1; i >= 0; i-- {
		e := p.files[i]
		if e.Path == "." {
			continue
		}
		if !e.Mode.IsDir() {
			hash, err := digest(p.reader, e.Path)
			if err != nil {
				return err
			}
			if hash != e.Hash {
				return fmt.Errorf("legacy file changed before cleanup: %s", e.Path)
			}
		}
		if err := p.reader.Remove(e.Path); err != nil {
			return err
		}
	}
	info, err := p.reader.Stat(".")
	if err != nil {
		return err
	}
	p.reader.Close()
	p.reader = nil
	current, err := os.Lstat(p.Path)
	if err != nil {
		return err
	}
	if unsafeLink(current) || !os.SameFile(info, current) {
		return fmt.Errorf("legacy source changed before cleanup: %s", p.Path)
	}
	return os.Remove(p.Path)
}

// A cleanup error restores files already removed, including earlier sources.
// Verified portable copies remain available even if the filesystem also blocks restoration.
func (p *migration) restore() error {
	path, err := canonical(p.Path)
	if err != nil {
		return err
	}
	if !samePath(path, p.Path) {
		return fmt.Errorf("legacy boundary changed: %s", p.Path)
	}
	if err := os.MkdirAll(p.Path, 0700); err != nil {
		return err
	}
	original, err := os.OpenRoot(p.Path)
	if err != nil {
		return err
	}
	defer original.Close()
	portable, err := os.OpenRoot(p.root)
	if err != nil {
		return err
	}
	defer portable.Close()
	for _, e := range p.files {
		ok, err := available(original, e.Path, e)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("legacy data changed during cleanup: %s", e.Path)
		}
		if e.Mode.IsDir() {
			err = original.MkdirAll(e.Path, 0700)
		} else {
			err = copyFile(portable, p.targets[e.Path], original, e.Path, e)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
