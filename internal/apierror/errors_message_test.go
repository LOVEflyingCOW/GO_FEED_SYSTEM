package apierror

import (
	"errors"
	"fmt"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// 多层包装的业务错误：状态码按最里层算，文案和错误码也只取最里层那个，不带内部上下文。
func TestErrorResponse_UnwrapsToInnermostKnownMessage(t *testing.T) {
	wrapped := fmt.Errorf("failed to save video: %w", fmt.Errorf("save: %w", ErrInvalidFileType))

	assert.Equal(t, 400, ClassifyHTTPStatus(wrapped))
	assert.Equal(t, gin.H{"error": ErrInvalidFileType.Error(), "code": CodeInvalidFileType}, ErrorResponse(wrapped))

	// 没有识别出来的错误保持原样，也没有错误码
	plain := errors.New("dial tcp 10.0.0.1:3306: connection refused")
	assert.Equal(t, gin.H{"error": plain.Error()}, ErrorResponse(plain))
	assert.Equal(t, gin.H{"error": "no error"}, ErrorResponse(nil))
}

// 包装后的 401 / 404 / 409 / 429 / 403 错误，文案和错误码同样只取最里层。
func TestErrorResponse_StatusGroupsUnchanged(t *testing.T) {
	cases := []struct {
		inner error
		code  int
	}{
		{ErrInvalidCredentials, 401},
		{ErrVideoNotFound, 404},
		{ErrUsernameTaken, 409},
		{ErrTooManyAttempts, 429},
		{ErrAccessDenied, 403},
	}
	for _, tc := range cases {
		wrapped := fmt.Errorf("context: %w", tc.inner)
		assert.Equal(t, tc.code, ClassifyHTTPStatus(wrapped), tc.inner.Error())
		assert.Equal(t, gin.H{"error": tc.inner.Error(), "code": CodeOf(tc.inner)}, ErrorResponse(wrapped), tc.inner.Error())
	}
}
