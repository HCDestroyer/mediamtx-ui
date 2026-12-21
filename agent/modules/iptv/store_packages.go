// Packages: the bouquets a subscription includes and its limits.
package iptv

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ---- packages ----

func (s *Store) bouquetIDs(query string, id int64) ([]int64, error) {
	rows, err := s.db.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var b int64
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

const packageCols = `id, name, screens, max_devices, active, COALESCE(argos_plan, ''), company_id, version, start_channel, start_always, price`

func scanPackage(sc interface{ Scan(...any) error }) (Package, error) {
	var p Package
	var active, always int
	err := sc.Scan(&p.ID, &p.Name, &p.Screens, &p.MaxDevices, &active, &p.ArgosPlan, &p.CompanyID, &p.Version, &p.StartChannel, &always, &p.Price)
	p.Active = active == 1
	p.StartAlways = always == 1
	return p, err
}

// Packages lists the packages with their bouquets.
func (s *Store) Packages() ([]Package, error) {
	rows, err := s.db.Query(`SELECT ` + packageCols + ` FROM packages ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	var out []Package
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for i := range out {
		if out[i].Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, out[i].ID); err != nil {
			return nil, err
		}
	}
	if out == nil {
		out = []Package{}
	}
	return out, nil
}

// Package returns one package.
func (s *Store) Package(id int64) (Package, error) {
	p, err := scanPackage(s.db.QueryRow(`SELECT `+packageCols+` FROM packages WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}
	p.Bouquets, err = s.bouquetIDs(`SELECT bouquet_id FROM package_bouquets WHERE package_id = ? ORDER BY pos`, id)
	return p, err
}

// PackageByArgosPlan finds the package of an Argos plan.
func (s *Store) PackageByArgosPlan(plan string) (Package, error) {
	var id int64
	err := s.db.QueryRow(`SELECT id FROM packages WHERE argos_plan = ?`, plan).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Package{}, ErrNotFound
	}
	if err != nil {
		return Package{}, err
	}
	return s.Package(id)
}

func (s *Store) checkBouquets(tx *sql.Tx, ids []int64) error {
	for _, b := range ids {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM bouquets WHERE id = ?`, b).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: bouquet %d does not exist", ErrInvalid, b)
		}
	}
	return nil
}

// PutPackage creates (ID 0) or replaces a package with its bouquets.
func (s *Store) PutPackage(p Package) (Package, error) {
	p.Name = clean(p.Name, 80)
	p.ArgosPlan = clean(p.ArgosPlan, 64)
	p.CompanyID = clean(p.CompanyID, 64)
	if p.Name == "" {
		return p, fmt.Errorf("%w: the package needs a name", ErrInvalid)
	}
	if p.Screens < 1 || p.Screens > 500 {
		return p, fmt.Errorf("%w: screens must be 1 to 500", ErrInvalid)
	}
	if p.MaxDevices < 0 || p.MaxDevices > 1000 {
		return p, fmt.Errorf("%w: devices must be 0 to 1000", ErrInvalid)
	}
	if p.Bouquets == nil {
		p.Bouquets = []int64{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err := s.checkBouquets(tx, p.Bouquets); err != nil {
		return p, err
	}
	var plan any
	if p.ArgosPlan != "" {
		plan = p.ArgosPlan
	}
	if p.ID == 0 {
		res, err := tx.Exec(`INSERT INTO packages(name, screens, max_devices, active, argos_plan, company_id, version) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			p.Name, p.Screens, p.MaxDevices, b2i(p.Active), plan, p.CompanyID, p.Version)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return p, fmt.Errorf("%w: another package has that Argos plan", ErrExists)
			}
			return p, err
		}
		p.ID, _ = res.LastInsertId()
	} else {
		res, err := tx.Exec(`UPDATE packages SET name = ?, screens = ?, max_devices = ?, active = ?, argos_plan = ?, company_id = ?, version = ? WHERE id = ?`,
			p.Name, p.Screens, p.MaxDevices, b2i(p.Active), plan, p.CompanyID, p.Version, p.ID)
		if err != nil {
			return p, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return p, ErrNotFound
		}
	}
	if _, err := tx.Exec(`DELETE FROM package_bouquets WHERE package_id = ?`, p.ID); err != nil {
		return p, err
	}
	for i, b := range dedup(p.Bouquets) {
		if _, err := tx.Exec(`INSERT INTO package_bouquets(package_id, bouquet_id, pos) VALUES(?, ?, ?)`, p.ID, b, i); err != nil {
			return p, err
		}
	}
	return p, s.commit(tx)
}

// SetPackageStart sets the channel the package's TVs open when switched on ("" for none) and whether it wins over
// the viewer's last channel. It works on Argos packages too: Argos never sends nor overwrites it.
func (s *Store) SetPackageStart(id int64, channel string, always bool) (Package, error) {
	channel = clean(channel, 64)
	if channel == "" {
		always = false
	}
	res, err := s.exec(`UPDATE packages SET start_channel = ?, start_always = ? WHERE id = ?`, channel, b2i(always), id)
	if err != nil {
		return Package{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Package{}, ErrNotFound
	}
	return s.Package(id)
}

// DeletePackage removes a package no subscriber has.
func (s *Store) DeletePackage(id int64) error {
	var used int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM subscribers WHERE package_id = ?`, id).Scan(&used); err != nil {
		return err
	}
	if used > 0 {
		return fmt.Errorf("%w: %d subscribers have the package", ErrInUse, used)
	}
	res, err := s.exec(`DELETE FROM packages WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func dedup(in []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(in))
	for _, v := range in {
		if v != 0 && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
