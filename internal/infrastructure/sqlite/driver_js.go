package sqlite

import (
	"errors"
	"path/filepath"

	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/driver" // the "sqlite3" database/sql driver
	_ "github.com/ncruces/go-sqlite3/vfs/memdb"
)

// The demo's database (cmd/kipitid/demo_js.go), in the browser tab's memory: modernc.org/sqlite doesn't build there.

const driver = "sqlite3"

func dsn(path string) string {
	return "file:/" + filepath.Base(path) + "?vfs=memdb&_pragma=foreign_keys(ON)"
}

// isTaken is whether err is a unique value used twice.
func isTaken(err error) bool {
	return errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) || errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY)
}
