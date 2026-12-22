package postgres

import "testing"

func TestBindQueryPreservesQuotedAndCommentQuestionMarks(t *testing.T) {
 query := "UPDATE users SET enabled=? WHERE id=? AND username='?' /* ? */ -- ?\n AND role=?"
 want := "UPDATE users SET enabled=$1 WHERE id=$2 AND username='?' /* ? */ -- ?\n AND role=$3"
 if got:=BindQuery(query);got!=want { t.Fatalf("BindQuery()=%q want %q",got,want) }
}

func TestBindQueryPreservesDollarQuotedBodies(t *testing.T) {
 query := "SELECT $$?$$, $tag$?; ?$tag$, ?"
 want := "SELECT $$?$$, $tag$?; ?$tag$, $1"
 if got:=BindQuery(query);got!=want { t.Fatalf("BindQuery()=%q want %q",got,want) }
}

func TestSplitStatementsPreservesNestedCommentsAndQuotedSemicolons(t *testing.T) {
 script := "CREATE TABLE t(v TEXT DEFAULT 'a;b'); SELECT \"x;y\"; SELECT $tag$begin; end$tag$; /* outer ; /* nested ; */ still ; */ SELECT 4;"
 got:=SplitStatements(script)
 if len(got)!=4 { t.Fatalf("got %d statements: %#v",len(got),got) }
}
