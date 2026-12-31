package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The key is the local filename, independent of root/disabled. A rename
// (including a tag edit) migrates every reference under the same lock.
type ModCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type ModPart struct {
	File string `json:"file"`
	Kind string `json:"kind"`
	Use  bool   `json:"use"`
}

type ModPack struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Parts []ModPart `json:"parts"`
}

type ModLibrary struct {
	Root       string            `json:"root"`
	Revision   int               `json:"revision"`
	Categories []ModCategory     `json:"categories"`
	Classes    map[string]string `json:"classes"`
	Roles      map[string]string `json:"roles"`
	Packs      []ModPack         `json:"packs"`
	Auto       []string          `json:"auto"`
	Mode       string            `json:"mode"`
	Active     string            `json:"active"`
	Previous   []string          `json:"previous"`
	Picks      map[string]string `json:"picks"`
}

var baseCategories = []ModCategory{
	{"survivor", "幸存者建模"}, {"voice", "幸存者音效"}, {"infected", "特感建模"}, {"sound", "特感音效"}, {"platform", "动作平台"},
}

func (a *App) libraryPath() string {
	return filepath.Join(a.configDir, fmt.Sprintf("mods-%x.json", sha256.Sum256([]byte(modUpdatePathKey(a.rootDir)))))
}

func (a *App) libraryLocked() (ModLibrary, error) {
	l := ModLibrary{Root: a.rootDir, Categories: slices.Clone(baseCategories), Classes: map[string]string{}, Roles: map[string]string{}, Packs: []ModPack{}, Auto: []string{}, Mode: "solo"}
	if a.rootDir == "" || a.configDir == "" {
		return l, nil
	}
	if err := readJSONFile(a.libraryPath(), &l); err != nil && !errors.Is(err, os.ErrNotExist) {
		return l, fmt.Errorf("读取分类配置失败: %w", err)
	}
	if !strings.EqualFold(l.Root, a.rootDir) || l.Classes == nil || l.Roles == nil {
		return l, errors.New("分类配置与当前目录不匹配")
	}
	l.Root = a.rootDir
	return l, l.valid()
}

func (a *App) GetModLibrary() (ModLibrary, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.libraryLocked()
}

func (a *App) saveLibraryLocked(l *ModLibrary) error {
	if a.configDir == "" || a.rootDir == "" {
		return errors.New("请先选择 addons 目录")
	}
	if err := os.MkdirAll(a.configDir, 0700); err != nil {
		return err
	}
	l.Revision++
	return replaceModJSONFile(a.libraryPath(), l)
}

func (l ModLibrary) members() map[string]string {
	result := map[string]string{}
	for _, p := range l.Packs {
		for _, m := range p.Parts {
			if m.Kind != "platform" {
				result[m.File] = m.Kind
			}
		}
	}
	return result
}

func (l ModLibrary) valid() error {
	if !slices.Contains([]string{"solo", "pack", "mixed", "cross"}, l.Mode) {
		return errors.New("轮换模式无效")
	}
	if len(l.Categories) < len(baseCategories) || !slices.Equal(l.Categories[:len(baseCategories)], baseCategories) {
		return errors.New("不能更改内置分类")
	}
	names, ids := map[string]bool{"未分类": true, "全部": true}, map[string]bool{}
	for i, c := range l.Categories {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		if name == "" || names[name] || ids[c.ID] || (i >= len(baseCategories) && !strings.HasPrefix(c.ID, "custom-")) {
			return errors.New("分类名称或标识重复或无效")
		}
		names[name], ids[c.ID] = true, true
	}
	for _, id := range l.Auto {
		if !ids[id] {
			return errors.New("轮换分类不存在")
		}
	}
	for _, c := range l.Classes {
		if c != "none" && !ids[c] {
			return errors.New("文件分类无效")
		}
	}
	kinds := map[string]string{}
	seen := map[string]bool{}
	for _, p := range l.Packs {
		if !strings.HasPrefix(p.ID, "pack-") || seen[p.ID] || strings.TrimSpace(p.Name) == "" {
			return errors.New("组合包标识或名称无效")
		}
		seen[p.ID] = true
		files := map[string]bool{}
		body := false
		for _, m := range p.Parts {
			if files[m.File] {
				return fmt.Errorf("%s 中存在重复成员", p.Name)
			}
			files[m.File] = true
			if m.Kind == "platform" && l.Classes[m.File] == "platform" {
				continue
			}
			if l.Classes[m.File] != "survivor" {
				return errors.New("请将主体和联动组件归入幸存者建模，动作平台仅作引用")
			}
			if k := kinds[m.File]; k != "" && (k != "shared" || m.Kind != "shared") {
				return fmt.Errorf("%s 已由其他组合包使用", m.File)
			}
			kinds[m.File] = m.Kind
			switch m.Kind {
			case "model", "whole":
				body = true
			case "required", "optional", "shared":
			default:
				return errors.New("组合包成员类型无效")
			}
		}
		if !body {
			return fmt.Errorf("%s 缺少主体", p.Name)
		}
	}
	return nil
}

func (a *App) SaveModLibrary(next ModLibrary) (ModLibrary, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	old, err := a.libraryLocked()
	if err != nil {
		return old, err
	}
	if next.Root != a.rootDir || next.Revision != old.Revision {
		return old, errors.New("目录或分类已变化，请刷新后重试")
	}
	next.Active, next.Previous, next.Picks = old.Active, old.Previous, old.Picks
	if err := next.valid(); err != nil {
		return old, err
	}
	if old.Active != "" && !slices.EqualFunc(old.Packs, next.Packs, func(p, q ModPack) bool {
		return p.ID == q.ID && p.Name == q.Name && slices.Equal(p.Parts, q.Parts)
	}) {
		return old, errors.New("请先在组合包管理中恢复单人建模，再编辑成员")
	}
	for name, cat := range old.Classes {
		if old.Active != "" && cat == "survivor" && next.Classes[name] != cat {
			return old, errors.New("请先恢复单人建模，再调整幸存者建模分类")
		}
	}
	for name, cat := range next.Classes {
		if old.Active != "" && old.Classes[name] != cat && cat == "survivor" {
			return old, errors.New("请先恢复单人建模，再调整幸存者建模分类")
		}
	}
	err = a.saveLibraryLocked(&next)
	return next, err
}

func (a *App) moveLibraryEntryLocked(src, dst string, move func(string, string) error) error {
	old, name := filepath.Base(src), filepath.Base(dst)
	if old == name || a.configDir == "" || a.rootDir == "" {
		return move(src, dst)
	}
	if rel, err := filepath.Rel(a.rootDir, src); err != nil || !mcpModLocalLocation(rel) {
		return move(src, dst)
	}
	lib, err := a.libraryLocked()
	if err != nil {
		return err
	}
	class, ok := lib.Classes[old]
	if !ok {
		return move(src, dst)
	}
	if _, exists := lib.Classes[name]; exists {
		return fmt.Errorf("目标名称已有分类记录: %s", name)
	}
	if err := move(src, dst); err != nil {
		return err
	}
	delete(lib.Classes, old)
	lib.Classes[name] = class
	if role, ok := lib.Roles[old]; ok {
		delete(lib.Roles, old)
		lib.Roles[name] = role
	}
	for _, pack := range lib.Packs {
		for i, m := range pack.Parts {
			if m.File == old {
				pack.Parts[i].File = name
			}
		}
	}
	for i, file := range lib.Previous {
		if file == old {
			lib.Previous[i] = name
		}
	}
	for role, file := range lib.Picks {
		if file == old {
			lib.Picks[role] = name
		}
	}
	if err := a.saveLibraryLocked(&lib); err != nil {
		return errors.Join(err, move(dst, src))
	}
	return nil
}
