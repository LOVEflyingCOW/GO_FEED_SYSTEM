package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateSecret(t *testing.T) {
	cases := []struct {
		name    string
		secret  string
		wantErr error
	}{
		{"empty", "", ErrSecretEmpty},
		{"whitespace only", "   ", ErrSecretEmpty},
		{"too short", "short-secret", ErrSecretTooShort},
		{"boundary", strings.Repeat("a", MinimumSecretLen), nil},
		{"longer", strings.Repeat("b", 64), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSecret(tc.secret)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateSecret() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// 空密钥必须被拒绝，而且不能占用 sync.Once：之后的合法调用仍然要能生效。
func TestSetJWTSecret_RejectsEmpty(t *testing.T) {
	if err := SetJWTSecret(""); !errors.Is(err, ErrSecretEmpty) {
		t.Fatalf("SetJWTSecret(\"\") err = %v, want %v", err, ErrSecretEmpty)
	}
	if err := SetJWTSecret("   "); !errors.Is(err, ErrSecretEmpty) {
		t.Fatalf("SetJWTSecret(whitespace) err = %v, want %v", err, ErrSecretEmpty)
	}
	// 本包其他测试已经用非空密钥初始化过，这里只验证合法调用不再报错。
	if err := SetJWTSecret("fallback-secret-after-empty"); err != nil {
		t.Fatalf("SetJWTSecret(valid) after empty err = %v, want nil", err)
	}
}
