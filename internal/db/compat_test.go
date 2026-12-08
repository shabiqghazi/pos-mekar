package db

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Build windows/386 memakai modernc.org/sqlite v1.18.2 yang membawa SQLite 3.33.0
// (lebih tua dari build amd64). Uji ini menolak sintaks SQL yang baru ada setelah 3.33.
var tooNew = regexp.MustCompile(`(?i)\bRETURNING\b|->>|\bunixepoch\s*\(|\)\s*STRICT\b|\bMATERIALIZED\b|\bIS (NOT )?DISTINCT FROM\b|\b(RIGHT|FULL)( OUTER)? JOIN\b|\b(concat|concat_ws|octet_length|unhex|timediff|ceil|ceiling|floor|sqrt|pow|power|ln|log10|log2)\s*\(`)

func TestSQLCompatibleWithSQLite333(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "web", "docs", "dist", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !(strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".sql")) || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			code := line
			if strings.HasSuffix(p, ".go") {
				// Lewati komentar Go dan panggilan Go seperti pdf.Ln( / math.Floor(.
				if j := strings.Index(code, "//"); j >= 0 {
					code = code[:j]
				}
				code = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z_]+\(`).ReplaceAllString(code, "")
			} else if j := strings.Index(code, "--"); j >= 0 {
				code = code[:j]
			}
			if strings.HasSuffix(p, ".sql") && strings.Contains(line, "+goose Down") {
				break
			}
			if m := tooNew.FindString(code); m != "" {
				t.Errorf("%s:%d memakai %q yang tidak ada di SQLite 3.33 (build 32-bit)", p, i+1, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
