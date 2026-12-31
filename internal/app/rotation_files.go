package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type rotationMove struct{ from, to string }

// Check the entire batch before moving anything, including adjacent artwork
// and metadata. Never replace a file that appeared after the scan.
func (a *App) rotationMoves(root *os.Root, f VPKFile) ([]rotationMove, error) {
	from, err := filepath.Rel(a.rootDir, f.Path)
	if err != nil || !mcpModLocalLocation(from) || filepath.Base(from) != f.Name ||
		!strings.EqualFold(filepath.Ext(f.Name), ".vpk") ||
		(f.Location == "root") != f.Enabled {
		return nil, fmt.Errorf("无效文件状态: %s", f.Name)
	}
	to := f.Name
	if f.Enabled {
		to = filepath.Join("disabled", f.Name)
	}
	if err := checkMCPModParent(root, from, false); err != nil {
		return nil, err
	}
	if err := checkMCPModParent(root, to, true); err != nil {
		return nil, err
	}
	if err := checkTaskCoverMove(f.Path, filepath.Join(a.rootDir, to)); err != nil {
		return nil, err
	}
	var moves []rotationMove
	for _, ext := range append([]string{""}, vpkSidecarExtensions[:]...) {
		src, dst := from, to
		if ext != "" {
			src, dst = sidecarPath(from, ext), sidecarPath(to, ext)
		}
		if _, err := root.Lstat(dst); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("目标已存在，未覆盖: %s", dst)
		}
		st, err := root.Lstat(src)
		if ext != "" && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("文件类型异常: %s", src)
		}
		if ext == "" {
			entry, ok := a.vpkCache.Load(f.Path)
			if !ok || entry.(*VPKFileCache).Size != st.Size() || !entry.(*VPKFileCache).ModTime.Equal(st.ModTime()) {
				return nil, fmt.Errorf("文件已变化，请先刷新: %s", src)
			}
		}
		moves = append(moves, rotationMove{src, dst})
	}
	return moves, nil
}

// Confirm the new pack state only after every move succeeds. Roll back
// completed moves in reverse order, including a partially moved file group.
func commitRotation(moves []rotationMove, move func(string, string) error, save func() error) error {
	var err error
	n := 0
	for _, m := range moves {
		if err = move(m.from, m.to); err != nil {
			err = fmt.Errorf("移动 %s 失败: %w", m.from, err)
			break
		}
		n++
	}
	if err == nil {
		err = save()
	}
	if err != nil {
		for i := n - 1; i >= 0; i-- {
			m := moves[i]
			if undo := move(m.to, m.from); undo != nil {
				err = errors.Join(err, fmt.Errorf("回滚 %s 失败: %w", m.to, undo))
			}
		}
	}
	return err
}

func (a *App) applyRotationLocked(p *rotationPlan) error {
	var changed []VPKFile
	for _, enable := range []bool{false, true} {
		for name, f := range p.files {
			if f.Enabled != enable && p.enabled[name] == enable {
				changed = append(changed, f)
			}
		}
	}
	save := func() error {
		if p.changedPack {
			return a.saveLibraryLocked(p.lib)
		}
		return nil
	}
	if len(changed) == 0 {
		return save()
	}
	root, err := openDroppedFolder(a.rootDir)
	if err != nil {
		return err
	}
	defer root.Close()
	var moves []rotationMove
	for _, f := range changed {
		group, err := a.rotationMoves(root, f)
		if err != nil {
			return err
		}
		moves = append(moves, group...)
	}
	if err := commitRotation(moves, func(from, to string) error { return commitMCPModMove(root, from, to) }, save); err != nil {
		return err
	}

	// The disk transaction is complete. Reuse the normal cache, update history
	// and task-path handling while mu still excludes other file operations.
	for _, f := range changed {
		on := p.enabled[f.Name]
		if _, err := a.setVPKEnabledLocked(f.Path, &on, func(string, string) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}
