package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Rollback can itself be interrupted. A missing backup means either the
// original was never moved, or it has already been restored. Move published
// files back into their slots before restoring the originals, never deleting
// files that may have been changed externally.
func (t *editTransaction) rollback() error {
	var result error
	for i := len(t.Changes) - 1; i >= 0; i-- {
		result = errors.Join(result, t.restore(t.Changes[i]))
	}
	return result
}

func (t *editTransaction) restore(c editChange) error {
	backup := t.path(c.slot() + ".old")
	staged := t.path(c.slot() + ".new")
	previous := sidecarPath(t.VPK, c.OldExt)
	if c.OldExt != "" {
		stamp, err := readEditFile(t.root, backup, nil)
		if err != nil {
			return err
		}
		if stamp.info == nil {
			current, err := readEditFile(t.root, previous, nil)
			if err != nil {
				return err
			}
			if c.Before.matches(current) {
				return nil
			}
			// Another program changed the original before our first move.
			// A still-staged replacement and no backup mean there is
			// nothing to restore over that program's file.
			if current.info != nil && !c.After.matches(current) {
				if replacement, err := readEditFile(t.root, staged, nil); err == nil && c.After.matches(replacement) {
					return nil
				}
			}
			return fmt.Errorf("原文件无法核实：%s", previous)
		}
		if !c.Before.matches(stamp) {
			return fmt.Errorf("备份已被修改：%s", backup)
		}
	}

	target := sidecarPath(t.VPK, c.NewExt)
	newInfo, err := t.root.Lstat(staged)
	switch {
	case errors.Is(err, os.ErrNotExist):
		published, err := readEditFile(t.root, target, nil)
		if err != nil {
			return err
		}
		if published.info != nil {
			if !c.After.matches(published) {
				return fmt.Errorf("新文件已被修改：%s", target)
			}
			if err := commitMCPModMove(t.root, target, staged); err != nil {
				return err
			}
		}
	case err != nil:
		return err
	default:
		// On systems where no-replace uses link + unlink, a crash can leave
		// both names referring to the exact same file.
		if current, err := t.root.Lstat(target); err == nil && os.SameFile(current, newInfo) {
			stamp, err := readEditFile(t.root, staged, nil)
			if err != nil {
				return err
			}
			if !c.After.matches(stamp) {
				return fmt.Errorf("暂存文件已被修改：%s", staged)
			}
			if err := t.root.Remove(target); err != nil {
				return err
			}
		}
	}
	if c.OldExt == "" {
		return nil
	}
	if current, err := t.root.Lstat(previous); err == nil {
		if saved, err := t.root.Lstat(backup); err == nil && os.SameFile(current, saved) {
			return nil
		}
		return fmt.Errorf("原文件名被占用：%s", previous)
	}
	return commitMCPModMove(t.root, backup, previous)
}

// Windows may report a nonempty directory briefly while its last file
// awaits deletion. Retry only that same entry, never enumerate and purge.
func removeEditEntry(root *os.Root, name string, directory bool) error {
	var original os.FileInfo
	for attempt := 0; ; attempt++ {
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.IsDir() != directory || isDroppedLinkMode(info.Mode()) || (!directory && !info.Mode().IsRegular()) ||
			(original != nil && !os.SameFile(original, info)) {
			return fmt.Errorf("无效或已变化的暂存路径：%s", name)
		}
		original = info
		if err = root.Remove(name); err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if attempt == 4 {
			return err
		}
		time.Sleep((10 * time.Millisecond) << attempt)
	}
}

// Remove only the files we own, leaving the journal in place until all
// staging files are gone. Never recursively remove an imported directory.
func (t *editTransaction) cleanup() error {
	remove := func(name string) error {
		return removeEditEntry(t.root, t.path(name), false)
	}
	if len(t.Changes) == 0 {
		// Interrupted before the journal was published. A backup here
		// would indicate a lost journal, so leave the entire directory.
		for _, name := range []string{"meta.old", "image.old"} {
			if _, err := t.root.Lstat(t.path(name)); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("缺少编辑记录，无法确认备份状态：%s", name)
			}
		}
		for _, name := range []string{"meta.new", "image.new"} {
			if err := remove(name); err != nil {
				return err
			}
		}
	}
	for _, c := range t.Changes {
		for suffix, expected := range map[string]editFileStamp{".new": c.After, ".old": c.Before} {
			name := c.slot() + suffix
			if expected.Digest != "" {
				found, err := readEditFile(t.root, t.path(name), nil)
				if err != nil {
					return err
				}
				if found.info != nil && !expected.matches(found) {
					return fmt.Errorf("暂存文件发生变化：%s", name)
				}
			} else if suffix == ".old" {
				continue
			}
			if err := remove(name); err != nil {
				return err
			}
		}
	}
	for _, name := range []string{"preparing", "pending", "committed", "staging"} {
		if err := remove(name); err != nil {
			return err
		}
	}
	return removeEditEntry(t.root, t.Directory, true)
}

func (t *editTransaction) validRecord(dir string) bool {
	if t.Directory != dir || !validEditVPK(t.VPK) || len(t.Changes) < 1 || len(t.Changes) > 2 {
		return false
	}
	for i, c := range t.Changes {
		if i > 0 && c.slot() == t.Changes[0].slot() {
			return false
		}
		if c.NewExt == ".meta" {
			if c.OldExt != "" && c.OldExt != ".meta" {
				return false
			}
		} else if !slices.Contains(coverExts, c.NewExt) || (c.OldExt != "" && !slices.Contains(coverExts, c.OldExt)) {
			return false
		}
		if len(c.After.Digest) != 64 || (c.OldExt != "" && len(c.Before.Digest) != 64) ||
			(c.OldExt == "" && c.Before.Digest != "") {
			return false
		}
	}
	return true
}

// The scanner calls this only for directories containing edit markers,
// under the same locks as commitEditSidecars. Never replay an unrecognized
// journal, or restore a backup onto a different VPK installation.
func recoverEditTransactions(directory string) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || isDroppedLinkMode(entry.Type()) || !isEditTransactionDir(entry.Name()) {
			continue
		}
		if err := recoverEditTransaction(root, entry.Name()); err != nil {
			return fmt.Errorf("未能恢复 MOD 编辑，请保留备份 %s：%w", filepath.Join(directory, entry.Name()), err)
		}
	}
	return nil
}

func recoverEditTransaction(root *os.Root, dir string) error {
	info, err := root.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || isDroppedLinkMode(info.Mode()) || !isEditTransactionDir(dir) {
		return errors.New("编辑暂存目录无效")
	}
	var marker []byte
	if _, err := readEditFile(root, filepath.Join(dir, "staging"), &marker); err != nil {
		return err
	}
	if marker == nil {
		// Crash after deleting the last marker or just after mkdir. Never
		// sweep the contents of a lookalike directory without a marker.
		f, err := root.Open(dir)
		if err != nil {
			return err
		}
		_, err = f.ReadDir(1)
		f.Close()
		if errors.Is(err, io.EOF) {
			return removeEditEntry(root, dir, true)
		}
		return err
	}
	if string(marker) != dir {
		return errors.New("编辑暂存标记与目录不匹配")
	}
	for _, state := range []string{"pending", "committed"} {
		var record []byte
		if _, err := readEditFile(root, filepath.Join(dir, state), &record); err != nil {
			return err
		}
		if record == nil {
			continue
		}
		var t editTransaction
		if json.Unmarshal(record, &t) != nil || !t.validRecord(dir) {
			return errors.New("无法识别编辑记录")
		}
		t.root = root
		if state == "pending" {
			current, err := readEditFile(root, t.VPK, nil)
			if err != nil {
				return err
			}
			if current.info == nil || !t.Identity.matches(current) {
				return errors.New("原 VPK 已移动或改变")
			}
			if err := t.rollback(); err != nil {
				return err
			}
		}
		return t.cleanup()
	}
	t := editTransaction{Directory: dir, root: root}
	return t.cleanup()
}
