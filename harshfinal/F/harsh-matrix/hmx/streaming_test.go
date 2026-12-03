package hmx

import (
	"os"
	"reflect"
	"testing"

	pg "github.com/goceleris/celeris/driver/postgres"
)

// HM_STREAMING=1 (database/sql arms): the Connector uses WithStreaming (loop mode) on trees that have it (#1441: direct is the
// default there); for the registered driver the DSN gets streaming=true. Done by reflection so the harness still builds on
// trees without #1441.
func streamingOn() bool { return os.Getenv("HM_STREAMING") == "1" }

func applyStreaming(t testing.TB, cn *pg.Connector) *pg.Connector {
	m := reflect.ValueOf(cn).MethodByName("WithStreaming")
	if !m.IsValid() {
		t.Fatal("HM_STREAMING=1 but this tree has no Connector.WithStreaming")
	}
	return m.Call(nil)[0].Interface().(*pg.Connector)
}

func streamingDSN(d string) string {
	if !streamingOn() {
		return d
	}
	sep := "?"
	for _, c := range d {
		if c == '?' {
			sep = "&"
		}
	}
	return d + sep + "streaming=true"
}
