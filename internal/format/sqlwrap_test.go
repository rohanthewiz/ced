// =============================================================================
// File: internal/format/sqlwrap_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package format

import (
	"fmt"
	"strings"
	"testing"
)

// mustFormatSQLWidth is mustFormatSQL at a chosen width: formats, fails
// on an error, and checks the result is a fixed point at that width.
// Narrow widths keep a test's input short while still wrapping it.
func mustFormatSQLWidth(t *testing.T, src string, width int) string {
	t.Helper()
	out, err := formatSQLWidth([]byte(src), width)
	if err != nil {
		t.Fatalf("formatSQLWidth: %v", err)
	}
	again, err := formatSQLWidth(out, width)
	if err != nil {
		t.Fatalf("formatSQLWidth(own output): %v", err)
	}
	if string(again) != string(out) {
		t.Errorf("not idempotent at width %d:\nonce:\n%s\ntwice:\n%s", width, out, again)
	}
	return string(out)
}

// benchWrapSQL is synthetic SQL in which every statement has a line over
// 80 columns: a query with a long call and IN list, a foreign key, and a
// table whose column definition runs long.
func benchWrapSQL(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "SELECT o.id, coalesce(o.customer_name, c.display_name, 'unknown customer') AS name, "+
			"count(*) FROM orders_%d o JOIN customers c ON c.id = o.customer_id AND c.region = o.region "+
			"WHERE o.status IN ('pending', 'processing', 'shipped', 'delivered', 'cancelled') GROUP BY 1, 2;\n", i)
		fmt.Fprintf(&b, "ALTER TABLE ONLY public.orders_%d ADD CONSTRAINT orders_%d_customer_id_fkey "+
			"FOREIGN KEY (customer_id) REFERENCES public.customers (id) ON DELETE CASCADE;\n", i, i)
		fmt.Fprintf(&b, "CREATE TABLE t_%d (id bigint PRIMARY KEY, status text NOT NULL DEFAULT 'pending' "+
			"CHECK (status IN ('pending', 'processing', 'shipped', 'delivered')), note text);\n", i)
	}
	return b.String()
}

// TestSQLCells pins the column arithmetic the planner measures with:
// tabs to the editor's tab stop, wide runes as two cells, combining marks
// as none, controls as the editor's one-cell stand-in.
func TestSQLCells(t *testing.T) {
	cases := []struct {
		s    string
		col  int
		want int
	}{
		{"select", 0, 6},
		{"\t", 0, 4},
		{"\t", 2, 4},
		{"ab\tc", 0, 5},
		{"日本", 0, 4},
		{"e\u0301", 0, 1}, // e + combining acute: one cell
		{"a\x7fb", 0, 3},  // DEL drawn as a stand-in
		{"語\x7f", 0, 3},   // …on the grapheme path too
		{"語\t", 1, 4},     // a tab after a wide rune still stops at 4
		{"", 7, 7},
	}
	for _, c := range cases {
		if got := sqlCells(c.s, c.col); got != c.want {
			t.Errorf("sqlCells(%q, %d) = %d, want %d", c.s, c.col, got, c.want)
		}
	}
}

// TestFormatSQL_WrapExplodesALongList pins rule 2 on the commonest long
// line: an IN list goes one value per line, closed at its line's depth.
func TestFormatSQL_WrapExplodesALongList(t *testing.T) {
	got := mustFormatSQL(t, "SELECT id FROM orders WHERE status IN ('pending', 'processing', "+
		"'shipped', 'delivered', 'cancelled', 'refunded', 'returned');")
	checkSQL(t, got, `SELECT
    id
FROM
    orders
WHERE
    status IN (
        'pending',
        'processing',
        'shipped',
        'delivered',
        'cancelled',
        'refunded',
        'returned'
    );
`)
}

// TestFormatSQL_WrapKeepsAWrappedListWrapped is the bug half of N-142:
// a list the author had already put one value per line used to be JOINED
// by the layout (inline groups never break) into one line wider than any
// in the file. It now comes back as the author wrote it.
func TestFormatSQL_WrapKeepsAWrappedListWrapped(t *testing.T) {
	src := "SELECT id\nFROM orders\nWHERE status IN (\n  'pending',\n  'processing',\n  'shipped',\n" +
		"  'delivered',\n  'cancelled',\n  'refunded'\n);\n"
	got := mustFormatSQL(t, src)
	checkSQL(t, got, `SELECT
  id
FROM
  orders
WHERE
  status IN (
    'pending',
    'processing',
    'shipped',
    'delivered',
    'cancelled',
    'refunded'
  );
`)
}

// TestFormatSQL_WrapExplodesTheGroupThatOverflows pins which group rule 2
// picks: the outermost holding the overflow, with what follows it (the
// alias) kept on the closing line, and in VALUES only the tuple that is
// too long.
func TestFormatSQL_WrapExplodesTheGroupThatOverflows(t *testing.T) {
	got := mustFormatSQL(t, "SELECT coalesce(a.some_long_column_name, b.another_long_column_name, "+
		"c.yet_another_column_name, 'fallback') AS v FROM t;")
	checkSQL(t, got, `SELECT
    coalesce(
        a.some_long_column_name,
        b.another_long_column_name,
        c.yet_another_column_name,
        'fallback'
    ) AS v
FROM
    t;
`)

	got = mustFormatSQL(t, "INSERT INTO t (a, b, c, d) VALUES (1, 'some long string value here', 3, "+
		"'another long string value here', now()), (2, 'x', 3, 'y', now());")
	checkSQL(t, got, `INSERT INTO t (a, b, c, d)
VALUES
    (
        1,
        'some long string value here',
        3,
        'another long string value here',
        now()
    ),
    (2, 'x', 3, 'y', now());
`)
}

// TestFormatSQL_WrapBreaksDDLBeforeAKeywordPhrase pins rule 1 on DDL:
// the break goes before the latest keyword phrase that brings the line in
// (never between FOREIGN and KEY), a long line fills over several in one
// go at one continuation depth, and a keyword phrase beats a later comma.
func TestFormatSQL_WrapBreaksDDLBeforeAKeywordPhrase(t *testing.T) {
	got := mustFormatSQL(t, "ALTER TABLE order_items ADD CONSTRAINT order_items_order_id_fkey "+
		"FOREIGN KEY (order_id) REFERENCES orders (id) ON DELETE CASCADE;\n"+
		"ALTER TABLE ONLY public.orders ADD CONSTRAINT orders_customer_id_fkey "+
		"FOREIGN KEY (customer_id) REFERENCES public.customers (id) ON DELETE CASCADE;\n"+
		"CREATE INDEX CONCURRENTLY orders_customer_created_idx ON orders USING btree "+
		"(customer_id, created_at DESC, status) WHERE deleted_at IS NULL;\n"+
		"GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA public TO app_reader, app_writer;")
	checkSQL(t, got, `ALTER TABLE order_items ADD CONSTRAINT order_items_order_id_fkey
    FOREIGN KEY (order_id) REFERENCES orders (id) ON DELETE CASCADE;
ALTER TABLE ONLY public.orders ADD CONSTRAINT orders_customer_id_fkey
    FOREIGN KEY (customer_id) REFERENCES public.customers (id)
    ON DELETE CASCADE;
CREATE INDEX CONCURRENTLY orders_customer_created_idx ON orders
    USING btree (customer_id, created_at DESC, status) WHERE deleted_at IS NULL;
GRANT SELECT, INSERT, UPDATE ON ALL TABLES IN SCHEMA public
    TO app_reader, app_writer;
`)
}

// TestFormatSQL_WrapContinuesAColumnDefinition pins rule 1 inside the
// CREATE TABLE column list: a long column breaks before its constraint,
// one level under the column, rather than exploding the CHECK's list.
func TestFormatSQL_WrapContinuesAColumnDefinition(t *testing.T) {
	got := mustFormatSQL(t, "CREATE TABLE t (id bigint PRIMARY KEY, status text NOT NULL DEFAULT 'pending' "+
		"CHECK (status IN ('pending', 'processing', 'shipped', 'delivered')));")
	checkSQL(t, got, `CREATE TABLE t (
    id bigint PRIMARY KEY,
    status text NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'shipped', 'delivered'))
);
`)
}

// TestFormatSQL_WrapNeverStrandsAShortGroup pins rule 2's threshold: a
// group with one short item is never spread over three lines, even when
// it holds the overflow. The line breaks at keyword phrases instead.
func TestFormatSQL_WrapNeverStrandsAShortGroup(t *testing.T) {
	got := mustFormatSQLWidth(t, "ALTER TABLE items ADD FOREIGN KEY (order_id) REFERENCES orders (id);", 30)
	checkSQL(t, got, `ALTER TABLE items
    ADD FOREIGN KEY (order_id)
    REFERENCES orders (id);
`)
}

// TestFormatSQL_WrapKeepsClauseCommasInAGroup pins the groups whose
// commas are not their own: an aggregate's ORDER BY list stays on its
// item's line, and a window spec is one item (its PARTITION BY commas
// never break), continued at a keyword.
func TestFormatSQL_WrapKeepsClauseCommasInAGroup(t *testing.T) {
	got := mustFormatSQL(t, "SELECT string_agg(customer_name || ' <' || customer_email || '>', ', ' "+
		"ORDER BY created_at DESC, id) AS customers, sum(amount) OVER (PARTITION BY customer_id, region "+
		"ORDER BY created_at ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW) AS running FROM t;")
	checkSQL(t, got, `SELECT
    string_agg(
        customer_name || ' <' || customer_email || '>',
        ', ' ORDER BY created_at DESC, id
    ) AS customers,
    sum(amount) OVER (
        PARTITION BY customer_id, region ORDER BY created_at
            ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
    ) AS running
FROM
    t;
`)
}

// TestFormatSQL_WrapSkipsWordsThatBindBackwards pins sqlWrapWeak: at a
// width every line overflows, a line still never starts with DESC, NULLS,
// IN, NOT IN, IS, BETWEEN's AND or `WITH TIME ZONE`. (The NOT IN list is
// exploded instead, by rule 2.)
func TestFormatSQL_WrapSkipsWordsThatBindBackwards(t *testing.T) {
	got := mustFormatSQLWidth(t, "SELECT a FROM t WHERE created BETWEEN 1000000 AND 2000000 "+
		"AND b NOT IN (1, 2) AND c IS NOT NULL ORDER BY o.created_at DESC NULLS LAST;\n"+
		"CREATE TABLE t (created_at timestamp with time zone DEFAULT now() NOT NULL);", 20)
	checkSQL(t, got, `SELECT
    a
FROM
    t
WHERE
    created BETWEEN 1000000 AND 2000000
    AND b NOT IN (
        1,
        2
    )
    AND c IS NOT NULL
ORDER BY
    o.created_at DESC NULLS LAST;
CREATE TABLE t (
    created_at timestamp WITH time zone
        DEFAULT now()
        NOT NULL
);
`)
}

// TestFormatSQL_WrapInsideRoutineBodies pins wrapping one level down: a
// function header breaks before its `AS $$` (the pg_dump shape), a long
// IF header continues before an OR with THEN left on its last line, and a
// RAISE fills at its argument commas. Columns are the file's columns.
func TestFormatSQL_WrapInsideRoutineBodies(t *testing.T) {
	got := mustFormatSQL(t, "CREATE OR REPLACE FUNCTION f(p_order_id bigint) RETURNS void LANGUAGE plpgsql AS $$\n"+
		"BEGIN\n  IF p_order_id IS NULL OR p_order_id < 0 OR p_order_id > 1000000000 OR p_order_id = 42 THEN\n"+
		"    RAISE EXCEPTION 'Order % not found for customer % in region %', p_order_id, p_customer_id, "+
		"p_region USING ERRCODE = 'P0002';\n  END IF;\nEND;\n$$;")
	checkSQL(t, got, `CREATE OR REPLACE FUNCTION f(p_order_id bigint) RETURNS void LANGUAGE plpgsql
  AS $$
BEGIN
  IF p_order_id IS NULL OR p_order_id < 0 OR p_order_id > 1000000000
    OR p_order_id = 42 THEN
    RAISE EXCEPTION 'Order % not found for customer % in region %', p_order_id,
      p_customer_id, p_region USING ERRCODE = 'P0002';
  END IF;
END;
$$;
`)
}

// TestFormatSQL_WrapLeavesWhatItCannotBreak pins the limits: a string
// longer than the budget stays on its line (no token is ever split), and
// a trailing comment never makes the code before it wrap.
func TestFormatSQL_WrapLeavesWhatItCannotBreak(t *testing.T) {
	long := "'a very long string literal that is longer than eighty columns all by itself, really'"
	got := mustFormatSQL(t, "SELECT "+long+";\nSELECT a, b -- a trailing comment that runs well past the "+
		"eighty column budget\nFROM t;")
	checkSQL(t, got, "SELECT\n    "+long+";\nSELECT\n    a,\n    b -- a trailing comment that runs well past "+
		"the eighty column budget\nFROM\n    t;\n")
}

// TestFormatSQL_WrapCountsCellsNotBytes pins the measure: a line of wide
// runes that is short in runes but long on screen wraps, and a
// tab-indented file wraps where the tabs push it past 80 even though the
// same line in two-space indent fits.
func TestFormatSQL_WrapCountsCellsNotBytes(t *testing.T) {
	wide := "'" + strings.Repeat("語", 36) + "'" // 38 runes, 74 cells
	got := mustFormatSQL(t, "SELECT "+wide+" AS v;")
	checkSQL(t, got, "SELECT\n    "+wide+"\n        AS v;\n")

	// The item and its alias are 78 cells: 80 under a two-space indent,
	// which fits, and 82 under a tab, which does not.
	item := "coalesce(alpha_value, beta_value, gamma_value, delta_value, epsilon_xyzw)"
	spaces := mustFormatSQL(t, "SELECT\n  "+item+" AS v\nFROM\n  t;")
	checkSQL(t, spaces, "SELECT\n  "+item+" AS v\nFROM\n  t;\n")
	tabs := mustFormatSQL(t, "SELECT\n\t"+item+" AS v\nFROM\n\tt;")
	checkSQL(t, tabs, "SELECT\n\t"+item+"\n\t\tAS v\nFROM\n\tt;\n")
}

// TestFormatSQL_WrapFuzzFinds pins FuzzFormatSQL's finds (each also in
// testdata/fuzz/FuzzFormatSQL). Every one was a second Format moving
// lines the first had placed:
//
//   - a break before a broken CASE moved the CASE's later lines, and a
//     decision planned for one of them in the same run landed a level off
//     (plan's statement wait);
//   - a long bracketed list stepped one level deeper per run until the
//     run cap stopped it half wrapped (a run now fills the whole line,
//     and a continuation hangs at its own depth);
//   - a break planned inside a column list went stale when a later run
//     moved the list's opener (lines wait until the line opening their
//     frame is final).
func TestFormatSQL_WrapFuzzFinds(t *testing.T) {
	cases := []struct {
		src   string
		width int
		want  string
	}{
		{"000000 CASE''ELSE(0''0)", 13, "000000\n    CASE ''\n        ELSE (0 '' 0)\n"},
		{"0!0,0([000,0000,0000,0000,0000,0000,0000,0000,0000,0000,0000,0000,0000,000,0)", 8, ""},
		{"CREATE TABLE (''(''))00000 ,000 A0(00()00 NULL)", 15, ""},
	}
	for _, c := range cases {
		got := mustFormatSQLWidth(t, c.src, c.width)
		if c.want != "" {
			checkSQL(t, got, c.want)
		}
	}
}

// TestRunSQLLayout_RunsStayFew is the loop's budget: SQL whose every
// statement has a long line still settles in a couple of layout runs (one
// to decide, one to see nothing is left; a nested group adds one), never
// one run per decision. A regression here multiplies Format's time.
func TestRunSQLLayout_RunsStayFew(t *testing.T) {
	runs := func(src string) int {
		toks, err := lexSQL(src)
		if err != nil {
			t.Fatal(err)
		}
		match, err := matchSQLParens(toks)
		if err != nil {
			t.Fatal(err)
		}
		l, _ := runSQLLayout(toks, match, sqlIndent, true, 0, false, sqlWrapWidth)
		return l.wrap.runs
	}
	if n := runs("SELECT 1;"); n != 1 {
		t.Errorf("a file with no long line took %d runs, want 1", n)
	}
	if n := runs(benchWrapSQL(200)); n > 3 {
		t.Errorf("long-line SQL took %d runs, want at most 3", n)
	}
}

// TestSQLWrapWeak pins the words a wrapped line may not start with, and
// the neighbours that decide NOT and WITH.
func TestSQLWrapWeak(t *testing.T) {
	cases := []struct {
		src     string
		k       int
		between bool
		want    bool
	}{
		{"a DESC", 1, false, true},
		{"a IN (1)", 1, false, true},
		{"a AND b", 1, true, true}, // BETWEEN's AND
		{"a AND b", 1, false, false},
		{"a NOT IN (1)", 1, false, true},
		{"a NOT NULL", 1, false, false},
		{"timestamp WITH TIME ZONE", 1, false, true},
		{"x WITH (fillfactor = 70)", 1, false, false},
		{"a REFERENCES b", 1, false, false},
	}
	for _, c := range cases {
		toks, err := lexSQL(c.src)
		if err != nil {
			t.Fatal(err)
		}
		up := strings.ToUpper(toks[c.k].text)
		if got := sqlWrapWeak(toks, c.k, up, c.between); got != c.want {
			t.Errorf("sqlWrapWeak(%q, %d, between=%v) = %v, want %v", c.src, c.k, c.between, got, c.want)
		}
	}
}

// TestSQLEndsOperand pins what a keyword candidate must follow: a name,
// a literal, a closing bracket or a value keyword, never a structural
// keyword or an operator.
func TestSQLEndsOperand(t *testing.T) {
	cases := []struct {
		src  string
		p    int
		want bool
	}{
		{"t ON", 0, true},
		{"'x' ON", 0, true},
		{"(a) ON", 2, true},
		{"NULL DEFAULT", 0, true},
		{"FOREIGN KEY", 0, false},
		{"= ANY", 0, false},
		{"( a", 0, false},
	}
	for _, c := range cases {
		toks, err := lexSQL(c.src)
		if err != nil {
			t.Fatal(err)
		}
		match, _ := matchSQLParens(toks)
		l := newSQLLayout(toks, match, sqlIndent, true, 0, false)
		if got := sqlEndsOperand(l, c.p); got != c.want {
			t.Errorf("sqlEndsOperand(%q, %d) = %v, want %v", c.src, c.p, got, c.want)
		}
	}
}

// TestSQLOpensByList pins the ORDER BY / PARTITION BY detector: the BY
// must follow, so a column named order does not count.
func TestSQLOpensByList(t *testing.T) {
	for src, want := range map[string]bool{
		"ORDER BY a":     true,
		"partition by a": true,
		"ORDER, a":       false,
		"GROUP BY a":     false,
	} {
		toks, _ := lexSQL(src)
		if got := sqlOpensByList(toks, 0); got != want {
			t.Errorf("sqlOpensByList(%q) = %v, want %v", src, got, want)
		}
	}
}

// TestSQLWrapKeywordCand pins the split between the two candidate kinds:
// a token after a comma is a list item, anything else a phrase start.
func TestSQLWrapKeywordCand(t *testing.T) {
	toks, _ := lexSQL("a, b TO c")
	if sqlWrapKeywordCand(toks, 2) {
		t.Error("the item after a comma read as a keyword phrase")
	}
	if !sqlWrapKeywordCand(toks, 3) {
		t.Error("TO after an operand did not read as a keyword phrase")
	}
}

// TestSQLWrap_DecisionsAreNewOnce pins the loop's progress test: a
// decision already recorded is not new, so a run that only repeats old
// decisions ends the loop.
func TestSQLWrap_DecisionsAreNewOnce(t *testing.T) {
	wr := newSQLWrap(sqlIndent, sqlWrapWidth)
	if !wr.addBreak(3, 1) || wr.addBreak(3, 2) {
		t.Error("addBreak: first call should be new, the repeat not")
	}
	if wr.brk[3] != 1 {
		t.Errorf("a repeated break replaced the planned indent: %d", wr.brk[3])
	}
	if !wr.addExplode(5) || wr.addExplode(5) {
		t.Error("addExplode: first call should be new, the repeat not")
	}
	if wr.unitCells != 4 || newSQLWrap("\t", 80).unitCells != 4 || newSQLWrap("  ", 80).unitCells != 2 {
		t.Error("unitCells does not measure the indent unit")
	}
}

// BenchmarkFormatSQL_Wrapping measures Format on SQL where every
// statement needs wrapping: the cost of the extra layout run.
func BenchmarkFormatSQL_Wrapping(b *testing.B) {
	src := []byte(benchWrapSQL(500))
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := formatSQL(src); err != nil {
			b.Fatal(err)
		}
	}
}
