package app

import "fmt"

// Shared files keep their original state until the last using pack is stopped.
func (p *rotationPlan) backupFor(file string) (bool, bool) {
	for _, backup := range p.lib.Backups {
		if on, ok := backup[file]; ok {
			return on, true
		}
	}
	return false, false
}

func (p *rotationPlan) setCompanion(id, file string, on bool) {
	if p.lib.Backups[id] == nil {
		p.lib.Backups[id] = map[string]bool{}
	}
	original, held := p.backupFor(file)
	if !held {
		original = p.enabled[file]
	}
	p.lib.Backups[id][file] = original
	p.enabled[file] = on
}

func (p *rotationPlan) restorePack(id string) {
	original := p.lib.Backups[id]
	delete(p.lib.Backups, id)
	for file, on := range original {
		if _, held := p.backupFor(file); held {
			continue
		}
		if _, found := p.files[file]; found {
			p.enabled[file] = on
		} else {
			p.notes = append(p.notes, "已跳过缺失的文件 · "+file)
		}
	}
}

// Non-survivor packs own only the files the user selected. They never enter
// the character matching pool or replace another active pack.
func (p *rotationPlan) toggleStandalone(id string) error {
	for _, pack := range p.lib.Packs {
		if pack.ID != id || pack.Type == "survivor" {
			continue
		}
		p.changedPack = true
		if p.lib.Backups[id] != nil {
			p.restorePack(id)
			p.notes = append(p.notes, "已恢复启用前的文件状态 · "+pack.Name)
			return nil
		}
		choices, err := p.pickChoices(pack, true)
		if err != nil {
			return err
		}
		for _, m := range pack.Parts {
			if m.Kind == "platform" || m.Kind == "optional" && !m.Use {
				continue
			}
			enable := !m.isChoice() || choices[m.Group] == m.File
			if _, ok := p.files[m.File]; !ok {
				if !enable {
					continue
				}
				return fmt.Errorf("组合包 %s 缺少文件: %s", pack.Name, m.File)
			}
			p.setCompanion(id, m.File, enable)
		}
		p.notes = append(p.notes, "已启用组合包 · "+pack.Name)
		return nil
	}
	return fmt.Errorf("组合包不存在，请刷新")
}
