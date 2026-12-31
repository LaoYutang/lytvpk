package app

import (
	"fmt"
	"math/rand/v2"
)

func (l *ModLibrary) choiceActive(name string) bool {
	for _, pack := range l.Packs {
		if pack.ID != l.Active && l.Picks[pack.ID] == "" && l.Backups[pack.ID] == nil {
			continue
		}
		for _, m := range pack.Parts {
			if m.File == name && m.isChoice() {
				return true
			}
		}
	}
	return false
}

func (m ModPart) isChoice() bool {
	return m.Kind == "choice" || m.Kind == "random"
}

func (pack ModPack) choiceGroups() map[string][]ModPart {
	groups := map[string][]ModPart{}
	for _, m := range pack.Parts {
		if m.isChoice() {
			groups[m.Group] = append(groups[m.Group], m)
		}
	}
	return groups
}

// Category rotation may reuse an already active external component, but only
// explicit whole-pack activation can enable or disable another category.
func (p *rotationPlan) pickChoices(pack ModPack, apply bool) (map[string]string, error) {
	chosen := map[string]string{}
	for group, items := range pack.choiceGroups() {
		var candidates []string
		var locked string
		for _, m := range items {
			eligible := m.Kind == "random" || m.Use
			if !p.manual && p.lib.Classes[m.File] != "survivor" {
				if p.enabled[m.File] {
					if locked != "" || !eligible {
						return nil, fmt.Errorf("必选组「%s」与其他分类的启用状态冲突", group)
					}
					locked = m.File
				}
				continue
			}
			if _, ok := p.files[m.File]; ok && eligible {
				candidates = append(candidates, m.File)
			}
		}
		if locked != "" {
			candidates = []string{locked}
		}
		if len(candidates) == 0 {
			return nil, fmt.Errorf("必选组「%s」没有可用选项，请检查文件或手动启用整包", group)
		}
		if apply {
			file := candidates[rand.IntN(len(candidates))]
			chosen[group] = file
			p.notes = append(p.notes, pack.Name+" · "+group+" → "+file)
		}
	}
	return chosen, nil
}
