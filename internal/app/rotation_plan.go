package app

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
)

var survivorRoles = []string{"Bill", "Francis", "Louis", "Zoey", "Coach", "Ellis", "Nick", "Rochelle"}
var infectedRoles = []string{"tank", "witch", "hunter", "smoker", "boomer", "charger", "jockey", "spitter"}

// A plan starts with the actual state, never with an assumption that all
// non-selected files should be disabled. Only the requested pools are touched.
type rotationPlan struct {
	lib         *ModLibrary
	files       map[string]VPKFile
	members     map[string]string
	enabled     map[string]bool
	notes       []string
	changedPack bool
	manual      bool
}

func newRotationPlan(lib *ModLibrary, files map[string]VPKFile) *rotationPlan {
	p := &rotationPlan{lib: lib, files: files, members: lib.members(), enabled: map[string]bool{}}
	for name, f := range files {
		p.enabled[name] = f.Enabled
	}
	return p
}

func fileRoles(f VPKFile, roles []string) []string {
	var result []string
	for _, role := range roles {
		if slices.ContainsFunc(f.SecondaryTags, func(t string) bool { return strings.EqualFold(t, role) }) {
			result = append(result, role)
		}
	}
	return result
}

func (l *ModLibrary) rotationCategory(f VPKFile) string {
	if c := l.Classes[f.Name]; c != "" {
		return c
	}
	switch f.PrimaryTag {
	case "人物":
		return "character"
	case "武器":
		return "weapon"
	}
	return ""
}

func (p *rotationPlan) groupKeys(name, cat string) []string {
	f := p.files[name]
	_, held := p.backupFor(name)
	kind := p.members[name]
	if p.lib.rotationCategory(f) != cat || held || kind == "standalone" || (kind != "" && (cat == "survivor" || kind == "choice" || kind == "random")) {
		return nil
	}
	if cat == "character" || cat == "weapon" {
		var result []string
		for _, t := range f.SecondaryTags {
			if officialTags[t] {
				result = append(result, t)
			}
		}
		return result
	}
	var roles []string
	switch cat {
	case "voice", "survivor":
		roles = survivorRoles
	case "infected", "sound":
		roles = infectedRoles
	default:
		return []string{cat}
	}
	matches := fileRoles(f, roles)
	if len(matches) == 1 {
		return matches
	}
	if r := p.lib.Roles[name]; slices.Contains(matches, r) {
		return []string{r}
	}
	return nil
}

func (p *rotationPlan) rotateGroups(cat, label string) {
	groups := map[string][]string{}
	for name := range p.files {
		for _, role := range p.groupKeys(name, cat) {
			groups[role] = append(groups[role], name)
		}
	}
	// Original multi-tag items may win in more than one pool. Preserve every winner.
	winners := map[string]bool{}
	var touched []string
	for role, files := range groups {
		var off []string
		for _, name := range files {
			if !p.enabled[name] {
				off = append(off, name)
			}
		}
		if len(off) == len(files) || len(files) < 2 {
			continue
		}
		if len(off) == 0 {
			off = files
		}
		chosen := off[rand.IntN(len(off))]
		winners[chosen] = true
		touched = append(touched, files...)
		title := label
		if role != cat {
			title += " · " + role
		}
		p.notes = append(p.notes, title+" → "+chosen)
	}
	for _, name := range touched {
		p.enabled[name] = winners[name]
	}
	if len(touched) == 0 {
		p.notes = append(p.notes, label+"：没有已启用且可替换的分组")
	}
}

func (p *rotationPlan) packAvailable(pack ModPack, cross bool) bool {
	if pack.Type != "survivor" {
		return false
	}
	for _, m := range pack.Parts {
		if m.isChoice() || p.lib.Classes[m.File] != "survivor" {
			continue
		}
		if cross && (m.Kind == "model" || m.Kind == "whole") {
			continue // Cross-pack mode checks each candidate body separately.
		}
		if m.Kind == "platform" || m.Kind == "optional" && !m.Use {
			continue
		}
		if _, ok := p.files[m.File]; !ok {
			return false
		}
	}
	_, err := p.pickChoices(pack, false)
	return err == nil
}

// An empty ID restores the original solo set. A whole pack selects every
// body. Cross-pack selection includes only the chosen body and its companions.
func (p *rotationPlan) switchPacks(id string, selected map[string]string) error {
	l := p.lib
	if l.Active == "" && id == "" && len(l.Backups["survivor"]) == 0 {
		return nil
	}
	if p.manual {
		p.restorePack("survivor")
		if l.Active == "" && id == "" {
			p.changedPack = true
			p.notes = append(p.notes, "已恢复原配套组件状态")
			return nil
		}
	}
	if l.Active == "" {
		l.Previous = nil
		for name, on := range p.enabled {
			if on && l.Classes[name] == "survivor" && p.members[name] == "" {
				l.Previous = append(l.Previous, name)
			}
		}
	}
	next := map[string]bool{}
	if id == "" {
		for _, name := range l.Previous {
			if _, ok := p.files[name]; !ok {
				p.notes = append(p.notes, "已跳过缺失的单人建模 · "+name)
				continue
			}
			next[name] = true
		}
		l.Previous = nil
		p.notes = append(p.notes, "已恢复原单人建模")
	} else {
		for _, pack := range l.Packs {
			body, picked := selected[pack.ID]
			if pack.Type != "survivor" || (pack.ID != id && !picked) {
				continue
			}
			choices, err := p.pickChoices(pack, true)
			if err != nil {
				return err
			}
			for _, m := range pack.Parts {
				if m.Kind == "platform" || (!p.manual && l.Classes[m.File] != "survivor") || m.Kind == "optional" && !m.Use {
					continue
				}
				if picked && (m.Kind == "model" || m.Kind == "whole") && m.File != body {
					continue
				}
				enable := !m.isChoice() || choices[m.Group] == m.File
				if _, ok := p.files[m.File]; !ok {
					if !enable {
						continue
					}
					return fmt.Errorf("组合包 %s 缺少文件: %s", pack.Name, m.File)
				}
				if l.Classes[m.File] != "survivor" || p.members[m.File] == "standalone" {
					p.setCompanion("survivor", m.File, enable)
				} else {
					next[m.File] = enable
				}
			}
			if !picked {
				p.notes = append(p.notes, "已启用组合包 · "+pack.Name)
			}
		}
		if len(next) == 0 {
			return errors.New("组合包已不存在")
		}
	}
	for name := range p.files {
		if l.Classes[name] == "survivor" && p.members[name] != "standalone" {
			p.enabled[name] = next[name]
		}
	}
	l.Active, l.Picks = id, selected
	p.changedPack = true
	return nil
}

type crossPick struct{ role, pack, name, file string }

// Augmenting paths assign every survivor to a different pack. If an earlier
// choice blocks a role, try moving it to another pack before giving up.
func matchSurvivors(pool map[string][]crossPick, skip map[string]bool) map[string]crossPick {
	used := map[string]crossPick{}
	var assign func(string, map[string]bool) bool
	assign = func(role string, seen map[string]bool) bool {
		for _, item := range pool[role] {
			if skip[item.file] || seen[item.pack] {
				continue
			}
			seen[item.pack] = true
			if prev, ok := used[item.pack]; !ok || assign(prev.role, seen) {
				used[item.pack] = item
				return true
			}
		}
		return false
	}
	for _, role := range survivorRoles {
		assign(role, map[string]bool{})
	}
	return used
}

func (p *rotationPlan) cross() error {
	pool := map[string][]crossPick{}
	for _, pack := range p.lib.Packs {
		if !p.packAvailable(pack, true) {
			continue
		}
		for _, m := range pack.Parts {
			if m.Kind != "model" {
				continue
			}
			roles := fileRoles(p.files[m.File], survivorRoles)
			if len(roles) == 1 {
				r := roles[0]
				pool[r] = append(pool[r], crossPick{r, pack.ID, pack.Name, m.File})
			}
		}
	}
	for _, v := range pool {
		rand.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
	}
	old := map[string]bool{}
	for _, file := range p.lib.Picks {
		old[file] = true
	}
	picks := matchSurvivors(pool, old)
	if len(picks) < 8 {
		picks = matchSurvivors(pool, nil)
		if len(picks) != 8 {
			p.notes = append(p.notes, fmt.Sprintf("跨包轮换最多匹配 %d/8，当前建模保持不变", len(picks)))
			return nil
		}
		// If an alternative exists it must omit at least one previously used file.
		for file := range old {
			other := matchSurvivors(pool, map[string]bool{file: true})
			if len(other) == 8 {
				picks = other
				break
			}
		}
	}
	selected := map[string]string{}
	lines := map[string]string{}
	for id, v := range picks {
		selected[id] = v.file
		lines[v.role] = v.role + " · " + v.name + " → " + v.file
	}
	for _, r := range survivorRoles {
		p.notes = append(p.notes, lines[r])
	}
	return p.switchPacks("cross", selected)
}

func (p *rotationPlan) rotate(cat, mode string) error {
	if cat == "character" || cat == "weapon" {
		if cat == "character" && p.lib.Active != "" {
			p.notes = append(p.notes, "组合包使用中，跳过旧版人物轮换")
			return nil
		}
		label := "原版人物"
		if cat == "weapon" {
			label = "武器"
		}
		p.rotateGroups(cat, label)
		return nil
	}
	for _, c := range p.lib.Categories {
		if c.ID != cat {
			continue
		}
		if cat == "survivor" {
			if !p.hasSurvivor() {
				p.notes = append(p.notes, "幸存者建模全部禁用，跳过轮换")
				return nil
			}
			switch mode {
			case "cross":
				return p.cross()
			case "pack", "mixed":
				var ids []string
				for _, pack := range p.lib.Packs {
					if pack.ID != p.lib.Active && p.packAvailable(pack, false) {
						ids = append(ids, pack.ID)
					}
				}
				if mode == "mixed" && (p.lib.Active == "" || len(p.lib.Previous) > 0) {
					ids = append(ids, "")
				}
				if len(ids) == 0 {
					p.notes = append(p.notes, "没有可替换的完整组合包")
					return nil
				}
				if id := ids[rand.IntN(len(ids))]; id != "" {
					return p.switchPacks(id, nil)
				}
			case "solo":
			default:
				return errors.New("无法识别轮换模式")
			}
			if err := p.switchPacks("", nil); err != nil {
				return err
			}
		}
		p.rotateGroups(cat, c.Name)
		return nil
	}
	return errors.New("分类已失效，请刷新")
}

func (p *rotationPlan) hasSurvivor() bool {
	for name, on := range p.enabled {
		if on && p.lib.Classes[name] == "survivor" && p.members[name] != "standalone" {
			return true
		}
	}
	return false
}
