package auth

import (
	"strings"
	"testing"
	"time"
)

// ========== 纯逻辑测试：不需要任何外部依赖 ==========

func TestGenerateToken(t *testing.T) {
	// 准备：设置一个可预测的 secret
	SetJWTSecret("test-secret-for-jwt-unit-testing")

	token, err := GenerateToken(42, "alice")
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if token == "" {
		t.Fatal("token should not be empty")
	}
	// JWT 格式：xxx.yyy.zzz
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("invalid JWT format: got %d parts", len(parts))
	}
	t.Logf("generated token: %s", token)
}

func TestGenerateAndParseToken(t *testing.T) {
	SetJWTSecret("another-test-secret")

	accountID := uint(123)
	username := "bob"

	token, err := GenerateToken(accountID, username)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	// 解析回 claims
	claims, err := ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}

	if claims.AccountID != accountID {
		t.Errorf("AccountID mismatch: expected %d, got %d", accountID, claims.AccountID)
	}
	if claims.Username != username {
		t.Errorf("Username mismatch: expected %s, got %s", username, claims.Username)
	}

	// 检查签发时间合理
	if claims.IssuedAt == nil || time.Since(claims.IssuedAt.Time) > time.Minute {
		t.Error("issued_at seems invalid")
	}
}

func TestGenerateRefreshToken(t *testing.T) {
	token, err := GenerateRefreshToken(1)
	if err != nil {
		t.Fatalf("GenerateRefreshToken failed: %v", err)
	}
	if token == "" {
		t.Fatal("refresh token should not be empty")
	}

	// 两次调用应该产生不同的 token
	token2, _ := GenerateRefreshToken(1)
	if token == token2 {
		t.Error("two refresh tokens should be different")
	}
}

func TestParseToken_InvalidToken(t *testing.T) {
	SetJWTSecret("test-secret-invalid")

	tests := []struct {
		name  string
		token string
	}{
		{"empty string", ""},
		{"garbage text", "not.a.jwt"},
		{"valid format but wrong signature", "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJhY2NvdW50X2lkIjoxMjMsInVzZXJuYW1lIjoiYm9iIn0.fake-sig"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseToken(tt.token)
			if err == nil {
				t.Error("expected error for invalid token, got nil")
			}
		})
	}
}

func TestParseToken_WrongSigningMethod(t *testing.T) {
	// 测试无效/篡改后的 token 应被拒绝
	// 注意：由于 SetJWTSecret 使用 sync.Once，一旦初始化就不能更改，
	// 所以我们用手动构造的无效 token 来测试

	// 1. 正确生成的 token 可以解析
	token, _ := GenerateToken(1, "test")
	if _, err := ParseToken(token); err != nil {
		t.Errorf("valid token should parse, got %v", err)
	}

	// 2. 完全随机的字符串 token 应该无法解析
	invalidTokens := []string{
		"",
		"not.a.valid.token",
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload.wrongsignature",
		"A.B.C",
	}
	for _, bad := range invalidTokens {
		if _, err := ParseToken(bad); err == nil {
			t.Errorf("invalid token %q should not parse, but got no error", bad)
		}
	}

	// 3. 手动篡改签名部分：将最后一段（签名）改成随机字符
	parts := splitToken(token)
	if len(parts) == 3 {
		parts[2] = "ZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"
		tampered := parts[0] + "." + parts[1] + "." + parts[2]
		if _, err := ParseToken(tampered); err == nil {
			t.Error("tampered token signature should be rejected")
		}
	}
}

// 辅助函数：拆分 JWT token 为三段
func splitToken(token string) []string {
	result := []string{}
	current := 0
	for i, c := range token {
		if c == '.' {
			result = append(result, token[current:i])
			current = i + 1
		}
	}
	if current < len(token) {
		result = append(result, token[current:])
	}
	return result
}

func TestSetJWTSecret_Idempotent(t *testing.T) {
	// 由于 sync.Once，第二次设置应被忽略
	// 注意：这个测试有一定局限性，因为其他测试可能已经调用过 SetJWTSecret
	// 我们只验证调用不会 panic
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("SetJWTSecret panicked: %v", r)
		}
	}()
	SetJWTSecret("some-secret")
	SetJWTSecret("another-secret") // 应被忽略

	// 验证生成 token 仍然正常
	_, err := GenerateToken(1, "testuser")
	if err != nil {
		t.Errorf("token generation after multiple SetJWTSecret calls should work, got %v", err)
	}
}

// 边界：大 ID 号
func TestGenerateToken_LargeAccountID(t *testing.T) {
	SetJWTSecret("boundary-test-secret")
	_, err := GenerateToken(1<<30, "user_with_big_id")
	if err != nil {
		t.Errorf("large accountID should work, got %v", err)
	}
}
