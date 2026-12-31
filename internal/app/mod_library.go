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
	File  string `json:"file"`
	Kind  string `json:"kind"`
	Use   bool   `json:"use"`
	Group string `json:"group,omitempty"`
}

type ModPack struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Parts []ModPart `json:"parts"`
	Type  string    `json:"type"`
}

type ModLibrary struct {
	Root       string            `json:"root"`
	Revision   int               `json:"revision"`
	Categories []ModCategory     `json:"categories"`
	PackTypes  []ModCategory     `json:"packTypes"`
	Classes    map[string]string `json:"classes"`
	Roles      map[string]string `json:"roles"`
	Packs      []ModPack         `json:"packs"`
	Auto       []string          `json:"auto"`
	Mode       string            `json:"mode"`
	Active     string            `json:"active"`
	Previous   []string          `json:"previous"`
	// Only explicit whole-pack activation may take over other categories.
	Backups map[string]map[string]bool `json:"backups"`
	Picks   map[string]string          `json:"picks"`
}

var basePackTypes = []ModCategory{{"survivor", "幸存者"}, {"map", "地图"}}
var baseCategories = []ModCategory{
	{"survivor", "幸存者建模"}, {"voice", "幸存者音效"}, {"infected", "特感建模"}, {"sound", "特感音效"}, {"platform", "动作平台"},
}

func (a *App) libraryPath() string {
	return filepath.Join(a.configDir, fmt.Sprintf("mods-%x.json", sha256.Sum256([]byte(modUpdatePathKey(a.rootDir)))))
}

func (a *App) libraryLocked() (ModLibrary, error) {
	l := ModLibrary{Root: a.rootDir, Categories: slices.Clone(baseCategories), Classes: map[string]string{}, Roles: map[string]string{}, Packs: []ModPack{}, Auto: []string{}, Mode: "solo"}
	l.PackTypes = slices.Clone(basePackTypes)
	l.Backups = map[string]map[string]bool{}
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
	// Older libraries supported survivor packs only.
	for i := range l.Packs {
		if l.Packs[i].Type == "" {
			l.Packs[i].Type = "survivor"
		}
	}
	if l.Backups == nil {
		l.Backups = map[string]map[string]bool{}
	}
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
			if m.Kind != "platform" && result[m.File] != "standalone" {
				result[m.File] = m.Kind
				if p.Type != "survivor" {
					result[m.File] = "standalone"
				}
			}
		}
	}
	return result
}

func validateLabels(labels, base []ModCategory) (map[string]bool, error) {
	if len(labels) < len(base) {
		return nil, errors.New("不能删除内置项目")
	}
	names, ids := map[string]bool{"未分类": true, "全部": true}, map[string]bool{}
	for i, c := range labels {
		name := strings.ToLower(strings.TrimSpace(c.Name))
		if name == "" || names[name] || ids[c.ID] || (i < len(base) && base[i].ID != c.ID) || (i >= len(base) && !strings.HasPrefix(c.ID, "custom-")) {
			return nil, errors.New("分类或类型名称重复，或标识无效")
		}
		names[name], ids[c.ID] = true, true
	}
	return ids, nil
}

func (l ModLibrary) valid() error {
	if !slices.Contains([]string{"solo", "pack", "mixed", "cross"}, l.Mode) {
		return errors.New("轮换模式无效")
	}
	ids, err := validateLabels(l.Categories, baseCategories)
	if err != nil {
		return err
	}
	types, err := validateLabels(l.PackTypes, basePackTypes)
	if err != nil {
		return err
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
		if !types[p.Type] {
			return errors.New("请选择组合包类型")
		}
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
			if m.File == "" || (m.Group != "") != m.isChoice() {
				return fmt.Errorf("%s 的组件或必选组无效", p.Name)
			}
			if m.Kind == "platform" && l.Classes[m.File] == "platform" {
				continue
			}
			if l.Classes[m.File] == "platform" {
				return errors.New("动作平台仅可作为引用")
			}
			if k := kinds[m.File]; k != "" && (k != "shared" || m.Kind != "shared") {
				return fmt.Errorf("%s 已由其他组合包使用", m.File)
			}
			kinds[m.File] = m.Kind
			switch m.Kind {
			case "model", "whole":
				if p.Type != "survivor" || l.Classes[m.File] != "survivor" {
					return errors.New("请选择幸存者建模作为主体")
				}
				body = true
			case "main":
				if p.Type == "survivor" {
					return errors.New("幸存者包应指定单人或整合主体")
				}
				body = true
			case "required", "optional", "shared", "choice", "random":
			default:
				return errors.New("组合包成员类型无效")
			}
		}
		if !body {
			return fmt.Errorf("%s 缺少主体", p.Name)
		}
		for group, items := range p.choiceGroups() {
			count := 0
			for _, item := range items {
				if item.Kind != items[0].Kind {
					return fmt.Errorf("必选组「%s」的选择方式不一致", group)
				}
				if item.Use {
					count++
				}
			}
			if strings.TrimSpace(group) == "" || len(items) < 2 || (items[0].Kind == "choice" && count != 1) {
				return fmt.Errorf("必选组「%s」至少需要两个组件，固定选择时必须选中一个", group)
			}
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
	next.Backups = old.Backups
	if err := next.valid(); err != nil {
		return old, err
	}
	for _, p := range old.Packs {
		if old.Backups[p.ID] == nil && !(p.Type == "survivor" && (old.Active != "" || old.Backups["survivor"] != nil)) {
			continue
		}
		if !slices.ContainsFunc(next.Packs, func(q ModPack) bool {
			return p.ID == q.ID && p.Type == q.Type && slices.Equal(p.Parts, q.Parts)
		}) {
			return old, errors.New("请先停用正在使用的组合包，再编辑成员")
		}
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
	if !ok && lib.members()[old] == "" {
		return move(src, dst)
	}
	if _, exists := lib.Classes[name]; exists {
		return fmt.Errorf("目标名称已有分类记录: %s", name)
	}
	if err := move(src, dst); err != nil {
		return err
	}
	delete(lib.Classes, old)
	if ok {
		lib.Classes[name] = class
	}
	for _, backup := range lib.Backups {
		if on, found := backup[old]; found {
			delete(backup, old)
			backup[name] = on
		}
	}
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
