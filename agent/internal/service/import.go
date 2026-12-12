package service

import (
	"fmt"
	"reflect"
	"sort"

	"nodo/agent/internal/media"
)

// ImportPlan says what importing a list of services does.
type ImportPlan struct {
	Created, Updated, Unchanged, Removed []string
	// Warnings are problems that did not stop the import (a service that could not be started).
	Warnings []string
}

// planImportLocked validates the whole list and works out the changes; nothing is written. With replace, services
// that are not in the list are removed. Every service is checked against cfg, which may know receivers that are about
// to be created.
func (m *Manager) planImportLocked(list []Service, replace bool, cfg media.Config) (ImportPlan, []Service, error) {
	var plan ImportPlan
	seen := map[string]bool{}
	final := make([]Service, 0, len(list))
	for _, svc := range list {
		svc.Normalize()
		if err := svc.Validate(cfg); err != nil {
			return plan, nil, fmt.Errorf("service %q: %w", svc.ID, err)
		}
		if seen[svc.ID] {
			return plan, nil, fmt.Errorf("service %q is repeated", svc.ID)
		}
		seen[svc.ID] = true
		final = append(final, svc)
	}
	for id, it := range m.items {
		if seen[id] {
			continue
		}
		if replace {
			plan.Removed = append(plan.Removed, id)
		} else {
			final = append(final, it.svc)
		}
	}
	numbers := map[int]string{}
	for _, svc := range final {
		if svc.Number == 0 {
			continue
		}
		if other, dup := numbers[svc.Number]; dup {
			return plan, nil, fmt.Errorf("channel number %d is used by both %q and %q", svc.Number, other, svc.Name)
		}
		numbers[svc.Number] = svc.Name
	}
	for _, svc := range list {
		svc.Normalize()
		switch it, ok := m.items[svc.ID]; {
		case !ok:
			plan.Created = append(plan.Created, svc.ID)
		case reflect.DeepEqual(it.svc, svc):
			plan.Unchanged = append(plan.Unchanged, svc.ID)
		default:
			plan.Updated = append(plan.Updated, svc.ID)
		}
	}
	sort.Strings(plan.Removed)
	return plan, final, nil
}

// PlanImport reports what ApplyImport would do without changing anything.
func (m *Manager) PlanImport(list []Service, replace bool, cfg media.Config) (ImportPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plan, _, err := m.planImportLocked(list, replace, cfg)
	return plan, err
}

// ApplyImport adds or updates the services of the list (and with replace removes the others) as one step: the whole
// list is validated first and saved once, so a bad entry changes nothing. Running services are stopped, started or
// restarted to match the saved state; one that cannot start is reported as a warning and stays saved.
func (m *Manager) ApplyImport(list []Service, replace bool, cfg media.Config) (ImportPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plan, final, err := m.planImportLocked(list, replace, cfg)
	if err != nil {
		return plan, err
	}
	sort.Slice(final, func(i, j int) bool { return final[i].ID < final[j].ID })
	if err := m.store.Save(final); err != nil {
		return plan, err
	}
	for _, id := range plan.Removed {
		if it := m.items[id]; it != nil && it.rt != nil {
			it.rt.Stop()
		}
		delete(m.items, id)
	}
	for _, svc := range list {
		svc.Normalize()
		it, ok := m.items[svc.ID]
		switch {
		case !ok:
			it = &item{svc: svc}
			m.items[svc.ID] = it
			if svc.Enabled {
				if err := m.startLocked(it); err != nil {
					plan.Warnings = append(plan.Warnings, fmt.Sprintf("service %q was saved but could not start: %v", svc.ID, err))
				}
			}
		case !reflect.DeepEqual(it.svc, svc):
			if _, err := m.reconfigureLocked(it, svc); err != nil {
				plan.Warnings = append(plan.Warnings, fmt.Sprintf("service %q was saved but could not be restarted: %v", svc.ID, err))
			}
		}
	}
	return plan, nil
}
