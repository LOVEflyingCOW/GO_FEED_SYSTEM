package dbutil

import (
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// EscapeClause 是 LIKE 语句里跟在模式后面的 ESCAPE 子句。选 "=" 做转义符是因为它在 MySQL 和 SQLite 里
// 都不需要再写一层反斜杠，同一段 SQL 文本在两边都能直接用。
const EscapeClause = "ESCAPE '='"

var likeEscaper = strings.NewReplacer("=", "==", "%", "=%", "_", "=_")

// EscapeLike 让 keyword 在 LIKE 模式里按字面匹配：% 和 _ 不再当通配符用，
// 用户输入 "%" 或 "_" 时不会匹配到全部数据或被拖慢。
func EscapeLike(keyword string) string {
	return likeEscaper.Replace(keyword)
}

// ContainsPattern 返回“包含 keyword”的 LIKE 模式，通配符已转义；查询里要带上 EscapeClause。
func ContainsPattern(keyword string) string {
	return "%" + EscapeLike(keyword) + "%"
}

// LikeExpr 返回一个自带 ESCAPE 子句的 LIKE 条件片段，例如 "title LIKE ? ESCAPE '='"，
// 参数用 ContainsPattern 的结果。SQL 里 ESCAPE 只作用于紧挨着的那一个 LIKE，
// 所以多个 LIKE 用 OR 连起来时每一个都要单独带 ESCAPE。
func LikeExpr(column string) string {
	return column + " LIKE ? " + EscapeClause
}

// IsDuplicateKey 判断数据库错误是否为唯一索引冲突。
// GORM 开启 TranslateError 后各方言都会翻译成 gorm.ErrDuplicatedKey；没有翻译时再按 MySQL 1062 和 SQLite 的文案识别。
func IsDuplicateKey(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}
