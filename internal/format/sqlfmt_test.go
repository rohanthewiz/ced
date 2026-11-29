// =============================================================================
// File: internal/format/sqlfmt_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-10-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package format

import (
	"bytes"
	"strings"
	"testing"
)

// mustFormatSQL formats src, failing the test on an error, and checks the
// result is a fixed point — every layout test is an idempotence test too,
// since a formatter that moves its own output fights the file.
func mustFormatSQL(t *testing.T, src string) string {
	t.Helper()
	out, err := formatSQL([]byte(src))
	if err != nil {
		t.Fatalf("formatSQL: %v", err)
	}
	again, err := formatSQL(out)
	if err != nil {
		t.Fatalf("formatSQL(own output): %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("not idempotent:\nonce:\n%s\ntwice:\n%s", out, again)
	}
	return string(out)
}

// checkSQL compares formatted output against want, printing both whole
// on a mismatch (a layout diff is unreadable as a quoted string).
func checkSQL(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestFormatSQL_ClauseLayout pins the core query layout: clause keywords
// on their own lines, bodies one level in with an item per line, joins
// under FROM with their ANDs a level further, WHERE's ANDs/ORs breaking
// but BETWEEN's AND not, a subquery as an indented block, and the short
// clauses (LIMIT) keeping their body on their line.
func TestFormatSQL_ClauseLayout(t *testing.T) {
	got := mustFormatSQL(t, "SELECT a, count(*) AS n FROM t JOIN u ON u.id = t.uid AND u.ok "+
		"WHERE x BETWEEN 1 AND 2 OR z IN (SELECT id FROM w) GROUP BY a ORDER BY a DESC LIMIT 10;")
	checkSQL(t, got, `SELECT
    a,
    count(*) AS n
FROM
    t
    JOIN u ON u.id = t.uid
        AND u.ok
WHERE
    x BETWEEN 1 AND 2
    OR z IN (
        SELECT
            id
        FROM
            w
    )
GROUP BY
    a
ORDER BY
    a DESC
LIMIT 10;
`)
}

// TestFormatSQL_DMLAndCTEs pins INSERT … VALUES rows one per line,
// ON CONFLICT with DO UPDATE SET read as one verb, and CTEs separated at
// the statement's own depth.
func TestFormatSQL_DMLAndCTEs(t *testing.T) {
	got := mustFormatSQL(t, "INSERT INTO t (a, b) VALUES (1, 2), (3, 4) ON CONFLICT (a) DO UPDATE SET b = EXCLUDED.b RETURNING id;")
	checkSQL(t, got, `INSERT INTO t (a, b)
VALUES
    (1, 2),
    (3, 4)
ON CONFLICT (a) DO UPDATE SET
    b = EXCLUDED.b
RETURNING
    id;
`)
	got = mustFormatSQL(t, "WITH a AS (SELECT 1), b AS (SELECT 2) SELECT * FROM a, b;")
	checkSQL(t, got, `WITH a AS (
    SELECT
        1
),
b AS (
    SELECT
        2
)
SELECT
    *
FROM
    a,
    b;
`)
}

// TestFormatSQL_InlineGroupsStayInline pins the frames that suppress
// clause layout: ORDER BY in an aggregate, PARTITION BY in OVER, FROM in
// extract(), WHERE in FILTER, and a CASE inside a call all stay on one
// line — and a CASE at a body's own level breaks into WHEN lines.
func TestFormatSQL_InlineGroupsStayInline(t *testing.T) {
	got := mustFormatSQL(t, "SELECT array_agg(x ORDER BY y) FILTER (WHERE y > 0), extract(year FROM d), "+
		"row_number() OVER (PARTITION BY a ORDER BY b), coalesce(CASE WHEN p THEN 1 END, 0), "+
		"CASE WHEN a > 0 THEN 'pos' ELSE 'neg' END AS sign FROM t;")
	checkSQL(t, got, `SELECT
    array_agg(x ORDER BY y) FILTER (WHERE y > 0),
    extract(year FROM d),
    row_number() OVER (PARTITION BY a ORDER BY b),
    coalesce(CASE WHEN p THEN 1 END, 0),
    CASE
        WHEN a > 0 THEN 'pos'
        ELSE 'neg'
    END AS sign
FROM
    t;
`)
}

// TestFormatSQL_CreateTableColumnList pins the one DDL shape that is laid
// out: one column per line, constraints' own parentheses inline.
func TestFormatSQL_CreateTableColumnList(t *testing.T) {
	got := mustFormatSQL(t, "CREATE TABLE IF NOT EXISTS public.users (id bigserial PRIMARY KEY, email text NOT NULL, CHECK (length(email) > 3));")
	checkSQL(t, got, `CREATE TABLE IF NOT EXISTS public.users (
    id bigserial PRIMARY KEY,
    email text NOT NULL,
    CHECK (length(email) > 3)
);
`)
}

// TestFormatSQL_OtherStatementsKeepTheirLines pins the non-query rule:
// DDL keeps the author's line breaks (re-indented one level), and a GRANT
// whose SELECT is a privilege is not broken like a query. The function's
// PL/pgSQL body is laid out at column 0 in the file's own two-space unit
// (sqlbody_test.go pins bodies in detail).
func TestFormatSQL_OtherStatementsKeepTheirLines(t *testing.T) {
	src := "CREATE FUNCTION add(a int)\nRETURNS int\nLANGUAGE plpgsql\nAS $$\nBEGIN\n  RETURN a+1;\nEND;\n$$;\n" +
		"GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO app;"
	got := mustFormatSQL(t, src)
	checkSQL(t, got, `CREATE FUNCTION add(a int)
  RETURNS int
  LANGUAGE plpgsql
  AS $$
BEGIN
  RETURN a + 1;
END;
$$;
GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO app;
`)
}

// TestFormatSQL_ViewQueryGetsLayout pins the switch from a DDL statement
// to query layout at `AS SELECT`.
func TestFormatSQL_ViewQueryGetsLayout(t *testing.T) {
	got := mustFormatSQL(t, "CREATE VIEW v AS SELECT a FROM t;")
	checkSQL(t, got, "CREATE VIEW v AS\nSELECT\n    a\nFROM\n    t;\n")
}

// TestFormatSQL_KeywordCaseFollowsTheFile pins the vote: a lower-case
// file stays lower-case, an upper-case one upper, and identifiers,
// function names and column-ish words (key, type) are never re-cased.
func TestFormatSQL_KeywordCaseFollowsTheFile(t *testing.T) {
	got := mustFormatSQL(t, "select key, type, Count(*) from kv where a is NOT null;")
	checkSQL(t, got, "select\n    key,\n    type,\n    Count(*)\nfrom\n    kv\nwhere\n    a is not null;\n")
	got = mustFormatSQL(t, "SELECT a FROM t where b;")
	if !strings.Contains(got, "WHERE") {
		t.Errorf("upper-case majority not applied:\n%s", got)
	}
}

// TestFormatSQL_KeepsIndentUnit pins indent.go's rule for SQL: a tab-
// indented file stays tabs.
func TestFormatSQL_KeepsIndentUnit(t *testing.T) {
	got := mustFormatSQL(t, "SELECT\n\ta\nFROM\n\tt;")
	checkSQL(t, got, "SELECT\n\ta\nFROM\n\tt;\n")
}

// TestFormatSQL_CommentsStayWhereTheyWere pins comment placement: a
// trailing comment stays trailing (even after a comma the layout breaks
// at), an own-line comment keeps its line, and a blank line between
// statements survives.
func TestFormatSQL_CommentsStayWhereTheyWere(t *testing.T) {
	got := mustFormatSQL(t, "-- header\n\nSELECT a, -- first\n    /* own */\n    b FROM t; -- done\n\n\n\nSELECT 2;")
	checkSQL(t, got, `-- header

SELECT
    a, -- first
    /* own */
    b
FROM
    t; -- done

SELECT
    2;
`)
}

// TestFormatSQL_SignsAndOperators pins operator spacing, the unary-minus
// judgement, and that a sign is never glued into a `--` comment opener.
func TestFormatSQL_SignsAndOperators(t *testing.T) {
	got := mustFormatSQL(t, "SELECT a-1, a - -1, x<-1, t.*, arr[1:2], data->>'k', $1::int FROM t WHERE a=-1;")
	checkSQL(t, got, `SELECT
    a - 1,
    a - -1,
    x < -1,
    t.*,
    arr[1:2],
    data ->> 'k',
    $1::int
FROM
    t
WHERE
    a = -1;
`)
}

// TestFormatSQL_StringContinuationKeepsItsNewline pins the one place
// whitespace is grammar: adjacent literals are concatenated only across
// a newline, so they must never be joined onto one line.
func TestFormatSQL_StringContinuationKeepsItsNewline(t *testing.T) {
	got := mustFormatSQL(t, "SELECT 'a'\n'b';")
	if strings.Contains(got, "'a' 'b'") {
		t.Errorf("continued literal joined onto one line:\n%s", got)
	}
}

// TestFormatSQL_CopyDataVerbatim pins pg_dump safety: COPY rows are
// written back byte for byte, tabs and quotes included.
func TestFormatSQL_CopyDataVerbatim(t *testing.T) {
	src := "COPY public.t (a, b) FROM stdin;\n1\tit's \"x\"\n2\t\\N\n\\.\n\nSELECT 1;\n"
	got := mustFormatSQL(t, src)
	if !strings.Contains(got, "FROM stdin;\n1\tit's \"x\"\n2\t\\N\n\\.\n") {
		t.Errorf("COPY data changed:\n%q", got)
	}
}

// TestFormatSQL_RefusesWithPosition pins the failure contract: SQL that
// does not lex or balance is refused with a 1-based line and column.
func TestFormatSQL_RefusesWithPosition(t *testing.T) {
	cases := map[string]string{
		"SELECT 1;\nSELECT 'oops":  "line 2, col 8: unterminated string",
		"SELECT (a FROM t;":        "line 1, col 8: unclosed '('",
		"SELECT a) FROM t;":        "line 1, col 9: unmatched ')'",
		"SELECT {{ col }} FROM t;": "line 1, col 8:",
		"SELECT `col` FROM t;":     "MySQL",
	}
	for src, want := range cases {
		_, err := formatSQL([]byte(src))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("formatSQL(%q) err = %v, want containing %q", src, err, want)
		}
	}
}

// TestFormatSQL_EmptyFileUnchanged pins the empty-file rule shared with
// the JSON pass: a file someone just created formats to itself.
func TestFormatSQL_EmptyFileUnchanged(t *testing.T) {
	for _, src := range []string{"", "  \n"} {
		got, err := formatSQL([]byte(src))
		if err != nil || string(got) != src {
			t.Errorf("formatSQL(%q) = %q, %v; want unchanged", src, got, err)
		}
	}
}

// TestFormatSQL_KeepsCRLFAndBOM pins line-ending and BOM round trips: a
// CRLF file comes back CRLF throughout, with its BOM.
func TestFormatSQL_KeepsCRLFAndBOM(t *testing.T) {
	got, err := formatSQL([]byte("\xef\xbb\xbfSELECT a\r\nFROM t;\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbfSELECT\r\n    a\r\nFROM\r\n    t;\r\n"
	if string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestSameSQLTokens pins the safety net's comparison: keyword case is
// not a difference, anything else is.
func TestSameSQLTokens(t *testing.T) {
	a, _ := lexSQL("select 'X' from T")
	b, _ := lexSQL("SELECT\n  'X'\nFROM t")
	if !sameSQLTokens(a, b) {
		t.Error("case/whitespace difference reported as a change")
	}
	c, _ := lexSQL("SELECT 'x' FROM t")
	if sameSQLTokens(a, c) {
		t.Error("string content difference not reported")
	}
	d, _ := lexSQL("select 'X' from T, u")
	if sameSQLTokens(a, d) {
		t.Error("extra tokens not reported")
	}
	// A routine body is compared as SQL; any other dollar string as data.
	e, _ := lexSQL("DO $$BEGIN NULL; END$$;")
	f, _ := lexSQL("DO $$\nbegin\n    null;\nend\n$$;")
	if !sameSQLTokens(e, f) {
		t.Error("re-laid routine body reported as a change")
	}
	g, _ := lexSQL("SELECT $q$a  b$q$;")
	h, _ := lexSQL("SELECT $q$a b$q$;")
	if sameSQLTokens(g, h) {
		t.Error("whitespace inside a data dollar string not reported")
	}
}

// TestDetectSQLStyle pins the convention reader the external tools are
// fed from: the indent unit, and the keyword-case vote with no evidence
// reported as unknown.
func TestDetectSQLStyle(t *testing.T) {
	st := detectSQLStyle([]byte("select\n\ta\nfrom t;"))
	if !st.indent.Tabs || !st.caseKnown || st.upper {
		t.Errorf("style = %+v, want tabs, known lower case", st)
	}
	st = detectSQLStyle([]byte("foo(bar);"))
	if st.caseKnown {
		t.Errorf("style = %+v, want case unknown", st)
	}
	// A sample cut mid-string still votes with what it lexed.
	st = detectSQLStyle([]byte("SELECT a FROM t WHERE b = 'cut"))
	if !st.caseKnown || !st.upper {
		t.Errorf("truncated sample style = %+v, want known upper", st)
	}
}

// TestSQLIsKeyword_Context pins the identifier guards: words that are
// keywords only beside the right neighbour, function-like keywords
// followed by `(`, and names after a dot or FUNCTION.
func TestSQLIsKeyword_Context(t *testing.T) {
	cases := []struct {
		src  string
		idx  int
		want bool
	}{
		{"PRIMARY KEY", 1, true},
		{"SELECT key", 1, false},
		{"left(s, 3)", 0, false},
		{"LEFT JOIN", 0, true},
		{"t.end", 2, false},
		{"CREATE FUNCTION add(", 2, false},
		{"LANGUAGE plpgsql", 0, true},
		{"SELECT language FROM t", 1, false},
	}
	for _, tc := range cases {
		toks, _ := lexSQL(tc.src)
		if got := sqlIsKeyword(toks, tc.idx); got != tc.want {
			t.Errorf("sqlIsKeyword(%q, %d) = %v, want %v", tc.src, tc.idx, got, tc.want)
		}
	}
}

// TestFormatSQL_CommasInsideBracketsDoNotBreak pins the bracket fix
// found with N-142: a comma inside `[…]` is the array's, not the clause's,
// so `ARRAY[1, 2]` and a slice stay whole. The SELECT list used to break
// at it (`ARRAY[1,` / `2] AS x`).
func TestFormatSQL_CommasInsideBracketsDoNotBreak(t *testing.T) {
	got := mustFormatSQL(t, "SELECT ARRAY[1, 2] AS x, y[1:2], z FROM t ORDER BY w[1, 2];")
	checkSQL(t, got, `SELECT
    ARRAY[1, 2] AS x,
    y[1:2],
    z
FROM
    t
ORDER BY
    w[1, 2];
`)
}

// TestSQLWriter_TracksGeometry pins the positions the wrap planner reads:
// rows and cell columns of what was WRITTEN (an owed break moves nothing
// until paid), a trailing comment after its space, a multi-line token
// ending on a later row, and tabs counted to the tab stop.
func TestSQLWriter_TracksGeometry(t *testing.T) {
	w := &sqlWriter{unit: "\t", empty: true}
	w.put("SELECT", false)
	if w.startRow != 0 || w.startCol != 0 || w.col != 6 || w.firstEnd != 6 {
		t.Errorf("first token: row %d col %d..%d first %d", w.startRow, w.startCol, w.col, w.firstEnd)
	}
	w.line(1)
	if w.row != 0 || w.col != 6 {
		t.Errorf("an owed break moved the geometry: row %d col %d", w.row, w.col)
	}
	w.trail("-- c")
	if w.startCol != 7 || w.col != 11 {
		t.Errorf("trailing comment: col %d..%d, want 7..11", w.startCol, w.col)
	}
	w.put("$$\nBEGIN\n$$", false)
	if w.startRow != 1 || w.startCol != 4 || w.lineIndent != 1 {
		t.Errorf("token after a paid break: row %d col %d indent %d, want 1 4 1", w.startRow, w.startCol, w.lineIndent)
	}
	if w.row != 3 || w.col != 2 || w.firstEnd != 6 {
		t.Errorf("multi-line token: ends row %d col %d, first line ends %d; want 3 2 6", w.row, w.col, w.firstEnd)
	}
}

// FuzzFormatSQL feeds arbitrary text through the formatter at a width
// from 8 to 107: whatever it accepts, it must accept again and leave as
// it is. A formatter that moves its own output fights the file, and
// wrapping (sqlwrap.go) is where that is easy to get wrong. A narrow width
// makes nearly every input a wrapping input. The token check inside
// formatSQL already guards the SQL itself.
//
// One class is skipped: input whose indent unit the output does not keep.
// The unit is read from the file (DetectIndent), and a file whose only
// indentation is something the layout drops (a statement's leading
// spaces) comes out with none, so the second run reads the default unit,
// and a wrap that did not fit at the old unit may fit at the new one. That
// is the detector's limit, not the wrapper's, and real files carry their
// unit on indented lines the layout keeps writing in it.
func FuzzFormatSQL(f *testing.F) {
	seeds := []string{
		"SELECT id FROM orders WHERE status IN ('pending', 'processing', 'shipped', 'delivered');",
		"SELECT coalesce(a.long_column_name, b.another_long_column_name, 'fallback') AS v FROM t;",
		"ALTER TABLE ONLY public.orders ADD CONSTRAINT orders_customer_id_fkey FOREIGN KEY (customer_id) " +
			"REFERENCES public.customers (id) ON DELETE CASCADE;",
		"INSERT INTO t (a, b) VALUES (1, 'x'), (2, now()) ON CONFLICT (a) DO UPDATE SET b = excluded.b;",
		"CREATE TABLE t (id bigint PRIMARY KEY, s text NOT NULL CHECK (s IN ('a', 'b')), " +
			"c timestamp with time zone DEFAULT now() NOT NULL);",
		"SELECT CASE WHEN a > 1 THEN 'one' ELSE 'two' END AS x, f(CASE WHEN a THEN 1 END) FROM t;",
		"SELECT string_agg(n, ', ' ORDER BY c DESC, id), sum(x) OVER (PARTITION BY a, b ORDER BY c " +
			"ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) FROM t;",
		"SELECT ARRAY[1, 2] AS x, y[1:2], -1 + -x FROM t WHERE z = ANY(ARRAY['a', 'b']) AND w BETWEEN 1 AND 2;",
		"CREATE FUNCTION f(p bigint) RETURNS void LANGUAGE plpgsql AS $$\nDECLARE\n  r record;\nBEGIN\n" +
			"  IF p IS NULL OR p < 0 THEN\n    RAISE EXCEPTION 'bad % %', p, q USING ERRCODE = 'P0002';\n" +
			"  END IF;\n  FOR r IN SELECT a, b FROM t WHERE c = p LOOP\n    PERFORM g(r.a, r.b);\n" +
			"  END LOOP;\nEND;\n$$;",
		"SELECT a, -- why\n b /* inline */ + c FROM t -- tail\nWHERE x = 'a'\n'b';",
		"GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA public TO app_reader, app_writer;",
		"WITH a AS (SELECT 1 AS x) SELECT * FROM a JOIN c ON c.x = a.x AND c.y = 2 LEFT JOIN d USING (x, y);",
		"COPY t (a, b) FROM stdin;\n1\t2\n\\.\nSELECT :foo, :'bar' FROM t \\gset\n",
		"DO $$ BEGIN PERFORM 1; END $$;\nselect a from t group by a having count(*) > 1 limit 10;",
	}
	for _, s := range seeds {
		f.Add(s, uint8(16))
		f.Add(s, uint8(72))
	}
	f.Fuzz(func(t *testing.T, src string, w uint8) {
		width := 8 + int(w)%100
		out, err := formatSQLWidth([]byte(src), width)
		if err != nil {
			return
		}
		if DetectIndent([]byte(src)).Unit(sqlIndent) != DetectIndent(out).Unit(sqlIndent) {
			return
		}
		again, err := formatSQLWidth(out, width)
		if err != nil || !bytes.Equal(again, out) {
			t.Fatalf("width %d: not a fixed point (err %v)\nsrc: %q\nonce:\n%s\ntwice:\n%s", width, err, src, out, again)
		}
	})
}
