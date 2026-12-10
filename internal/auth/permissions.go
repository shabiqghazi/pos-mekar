// Package auth berisi sesi login dan peta izin per peran (docs/02-system/04-hak-akses.md).
package auth

import "sort"

// Peran tetap empat; peta peran → izin ada di kode, bukan di database.
var rolePerms = map[string][]string{
	"admin": {
		"pos.use", "pos.void", "pos.return", "pos.reprint", "pos.debt_settle", "member.create",
		"admin.use", "dashboard.sales", "dashboard.stock", "product.view", "product.edit", "price.edit",
		"promo.manage", "member.manage", "supplier.view", "supplier.manage", "supplier.debt",
		"stock.receive", "stock.out", "stock.supplier_return", "stock.opname", "debt.view", "shift.view",
		"shift.force_close", "audit.view", "report.view", "import.run", "user.manage", "station.manage", "settings.manage",
		"ingredient.open", "ingredient.cancel", "coin.count",
		"pos.cash", "cash.manage", "finance.view", "finance.manage",
	},
	// P7: Admin & Supervisi boleh memakai aplikasi kasir (asumsi SA). Cabut "pos.*" di sini jika klien menolak.
	"supervisi": {
		"pos.use", "pos.void", "pos.return", "pos.reprint", "pos.debt_settle", "member.create",
		"admin.use", "dashboard.sales", "dashboard.stock", "product.view", "product.edit", "price.edit",
		"promo.manage", "member.manage", "supplier.view", "supplier.manage", "supplier.debt",
		"stock.receive", "stock.out", "stock.supplier_return", "stock.opname", "debt.view", "shift.view",
		"shift.force_close", "audit.view", "report.view", "import.run",
		"ingredient.open", "ingredient.cancel", "coin.count",
		"pos.cash", "cash.manage",
	},
	"gudang": {
		"admin.use", "dashboard.stock", "product.view", "supplier.view",
		"stock.receive", "stock.out", "stock.supplier_return", "stock.opname",
		"ingredient.open", "coin.count",
	},
	"kasir": {
		"pos.use", "pos.void", "pos.return", "pos.reprint", "pos.debt_settle", "member.create",
		"ingredient.open", "pos.cash",
	},
}

var permSet = func() map[string]map[string]bool {
	m := map[string]map[string]bool{}
	for role, ps := range rolePerms {
		m[role] = map[string]bool{}
		for _, p := range ps {
			m[role][p] = true
		}
	}
	return m
}()

// Has memeriksa apakah peran punya izin.
func Has(role, perm string) bool { return permSet[role][perm] }

// Permissions mengembalikan daftar izin peran (terurut).
func Permissions(role string) []string {
	out := append([]string(nil), rolePerms[role]...)
	sort.Strings(out)
	return out
}

// ValidRole memeriksa nama peran.
func ValidRole(role string) bool { _, ok := rolePerms[role]; return ok }

// RoleLabel adalah nama peran untuk tampilan.
func RoleLabel(role string) string {
	switch role {
	case "admin":
		return "Admin"
	case "supervisi":
		return "Supervisi"
	case "gudang":
		return "Admin Gudang"
	case "kasir":
		return "Kasir"
	}
	return role
}
