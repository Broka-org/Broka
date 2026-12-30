package library

import (
	"broka/internal/catalog"
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// Operate is a local CLI for Brokaver. The installed binary owns the schema,
// dependency checks, template validation, transaction and audit trail.
func (p Panel) Operate(ctx context.Context, args []string) error {
	config, addons, _, _ := p.names()
	var epoch, v int64
	if err := p.DB.QueryRow(ctx, "SELECT bundle_epoch,catalog_version FROM "+config).Scan(&epoch, &v); err != nil {
		return err
	}
	p.Config = M{"bundle_epoch": epoch, "catalog_version": v}
	p.Runtime = &Engine{}
	q := "SELECT id FROM users WHERE role='admin' AND NOT banned ORDER BY id LIMIT 1"
	if err := p.DB.QueryRow(ctx, q).Scan(&p.UID); err != nil {
		return err
	}
	if len(args) == 3 && (args[0] == "install" || args[0] == "remove" || args[0] == "enable" || args[0] == "disable") && keyPattern.MatchString(args[1]) {
		if n := p.changePackages(ctx, args[0], args[1], args[2]); n != 0 {
			return fmt.Errorf("package change rejected (%d)", n)
		}
		return nil
	}
	if len(args) != 0 {
		return fmt.Errorf("invalid action")
	}
	rows, err := p.DB.Query(ctx, "SELECT id,version,disabled FROM "+addons+" ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	type option struct {
		catalog.Item
		Installed int64
		Disabled  bool
	}
	disabled := map[string]bool{}
	installed := map[string]int64{}
	for rows.Next() {
		var id string
		var rv int64
		var off bool
		if e := rows.Scan(&id, &rv, &off); e != nil {
			return e
		}
		installed[id] = rv
		disabled[id] = off
	}
	if rows.Err() != nil {
		return rows.Err()
	}
	idx, err := catalog.Load(ctx, catalog.PackageSource(), catalog.Key())
	ok := err == nil && idx.Version >= v
	var list []option
	if ok {
		for _, i := range idx.Items {
			if i.Supports(p.product()) {
				list = append(list, option{i, installed[i.ID], disabled[i.ID]})
				delete(installed, i.ID)
			}
		}
	}
	for k, n := range installed {
		list = append(list, option{catalog.Item{ID: k}, n, disabled[k]})
	}
	return json.NewEncoder(os.Stdout).Encode(M{"Items": list, "Online": ok})
}
