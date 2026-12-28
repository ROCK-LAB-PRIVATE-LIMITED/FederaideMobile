package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rock-lab/fedlite/internal/config"
)

func ideSelectionPaths(workspace string, args []string) ([]string, error) {
	if len(args) == 0 || len(args) > 5000 {
		return nil, os.ErrInvalid
	}
	selected := make(map[string]bool, len(args))
	for _, arg := range args {
		path, err := ideWorkspacePath(workspace, arg)
		if err != nil || path == "." {
			return nil, os.ErrInvalid
		}
		selected[path] = true
	}
	paths := make([]string, 0, len(selected))
	for path := range selected {
		covered := false
		for parent := filepath.Dir(path); parent != "."; parent = filepath.Dir(parent) {
			if selected[parent] {
				covered = true
				break
			}
		}
		if !covered {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func shareIDESelection(workspace string, args []string, secrets config.SecretFilter) event {
	paths, err := ideSelectionPaths(workspace, args)
	if err != nil {
		return failure("share_file_failed", err)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return failure("share_file_failed", err)
	}
	defer root.Close()
	return zipWorkspaceSelection(root, paths, ".", "selection.zip", secrets)
}

func compressIDESelection(workspace, path string, args []string) event {
	directory, base, name := path, ".", "selection.zip"
	if len(args) == 0 {
		args = []string{path}
		directory = filepath.Dir(path)
		base, name = directory, filepath.Base(path)+".zip"
	}
	paths, err := ideSelectionPaths(workspace, args)
	if err != nil {
		return failure("ide_zip_failed", err)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return failure("ide_zip_failed", err)
	}
	defer root.Close()
	target, err := root.Open(directory)
	if err != nil {
		return failure("ide_zip_failed", err)
	}
	defer target.Close()
	destination := filepath.Join(directory, name)
	if _, err := root.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return failure("ide_zip_exists", nil)
		}
		return failure("ide_zip_failed", err)
	}
	// Stage above selected entries so the archive never includes itself.
	temporary := ".federaide-archive-" + rand.Text()
	output, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return failure("ide_zip_failed", err)
	}
	defer root.Remove(temporary)
	if err := errors.Join(writeWorkspaceZip(root, paths, base, output, config.SecretFilter{}), output.Close()); err != nil {
		return failure("ide_zip_failed", err)
	}
	source, err := root.Open(".")
	if err == nil {
		defer source.Close()
		err = renameIDEEntry(source, temporary, target, name)
	}
	if errors.Is(err, os.ErrExist) {
		return failure("ide_zip_exists", nil)
	}
	if err != nil {
		return failure("ide_zip_failed", err)
	}
	return event{"ok": true, "path": destination, "filename": name}
}

func pasteIDESelection(ctx context.Context, workspace, directory string, args []string, operation string) event {
	paths, err := ideSelectionPaths(workspace, args)
	if err != nil || (operation != "copy" && operation != "cut") {
		return failure("ide_transfer_failed", nil)
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return failure("ide_transfer_failed", err)
	}
	defer root.Close()
	target, err := root.Open(directory)
	if err != nil {
		return failure("ide_transfer_failed", err)
	}
	defer target.Close()
	targetInfo, err := target.Stat()
	if err != nil || !targetInfo.IsDir() {
		return failure("ide_transfer_failed", err)
	}
	targetPath, err := filepath.EvalSymlinks(filepath.Join(workspace, directory))
	if err != nil {
		return failure("ide_transfer_failed", err)
	}

	names := make(map[string]bool, len(paths))
	for _, source := range paths {
		name := filepath.Base(source)
		info, err := root.Lstat(source)
		if err != nil {
			return failure("ide_transfer_failed", err)
		}
		if operation == "cut" && source == filepath.Join(directory, name) {
			continue
		}
		_, err = root.Lstat(filepath.Join(directory, name))
		if names[name] || err == nil {
			return failure("ide_transfer_exists", nil)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return failure("ide_transfer_failed", err)
		}
		names[name] = true
		if !info.IsDir() {
			continue
		}
		realSource, err := filepath.EvalSymlinks(filepath.Join(workspace, source))
		if err != nil {
			return failure("ide_transfer_failed", err)
		}
		relative, err := filepath.Rel(realSource, targetPath)
		if err == nil && filepath.IsLocal(relative) {
			return failure("ide_transfer_inside_source", nil)
		}
	}

	completed := make([]string, 0, len(paths))
	for _, source := range paths {
		name := filepath.Base(source)
		err := ctx.Err()
		if err == nil {
			if operation == "copy" {
				err = stageIDEPathCopy(ctx, root, source, target, directory, name)
			} else if source != filepath.Join(directory, name) {
				var from *os.File
				from, err = root.Open(filepath.Dir(source))
				if err == nil {
					err = renameIDEEntry(from, name, target, name)
					_ = from.Close()
				}
			}
		}
		if err != nil {
			code := "ide_transfer_failed"
			if errors.Is(err, os.ErrExist) {
				code = "ide_transfer_exists"
			}
			result := failure(code, err)
			result["completed"] = completed
			return result
		}
		completed = append(completed, source)
	}
	return event{"ok": true, "completed": completed}
}

// Prepare the copy out of view and publish it with an exclusive rename.
func stageIDEPathCopy(ctx context.Context, root *os.Root, source string, target *os.File, directory, name string) error {
	stagePath := filepath.Join(directory, ".federaide-copy-"+rand.Text())
	if err := root.Mkdir(stagePath, 0o700); err != nil {
		return err
	}
	defer root.RemoveAll(stagePath)
	stage, err := root.Open(stagePath)
	if err != nil {
		return err
	}
	defer stage.Close()
	err = fs.WalkDir(root.FS(), filepath.ToSlash(source), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		destination := filepath.Join(stagePath, name, strings.TrimPrefix(strings.TrimPrefix(path, source), "/"))
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch mode := info.Mode(); {
		case mode.IsDir():
			return root.Mkdir(destination, mode.Perm()|0o700)
		case mode.IsRegular():
			src, err := root.Open(path)
			if err != nil {
				return err
			}
			defer src.Close()
			dst, err := root.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm())
			if err != nil {
				return err
			}
			_, err = io.Copy(dst, src)
			return errors.Join(err, dst.Close())
		case mode&os.ModeSymlink != 0:
			link, err := root.Readlink(path)
			if err != nil {
				return err
			}
			return root.Symlink(link, destination)
		default:
			return os.ErrInvalid
		}
	})
	if err != nil {
		return err
	}
	return renameIDEEntry(stage, name, target, name)
}
