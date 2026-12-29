package db

import "testing"

// 日志里的 SQL 只保留形状，参数值（密码哈希、token 等）不能出现。
func TestRedactLiterals(t *testing.T) {
	cases := []struct{ in, want string }{
		{"SELECT * FROM accounts WHERE username = 'alice' AND token = 'eyJhbGci.abc'", "SELECT * FROM accounts WHERE username = ? AND token = ?"},
		{`INSERT INTO t (a) VALUES ("it's")`, `INSERT INTO t (a) VALUES (?)`},
		{"UPDATE v SET n = n + 1 WHERE id = 5", "UPDATE v SET n = n + 1 WHERE id = 5"},
		{"SELECT * FROM t WHERE name = 'it''s' LIMIT 1", "SELECT * FROM t WHERE name = ? LIMIT 1"},
		{"SELECT * FROM t WHERE name = 'a\\'b' LIMIT 1", "SELECT * FROM t WHERE name = ? LIMIT 1"},
	}
	for _, c := range cases {
		if got := redactLiterals(c.in); got != c.want {
			t.Errorf("redactLiterals(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
