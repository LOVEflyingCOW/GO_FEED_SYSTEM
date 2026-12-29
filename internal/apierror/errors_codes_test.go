package apierror

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// allErrors 列出本包定义的全部业务错误。新增错误时加进来，下面的检查会要求它有状态码和唯一的错误码。
func allErrors() []error {
	return []error{
		ErrUnauthorized, ErrValidation, ErrUsernameTaken, ErrInvalidPassword, ErrInvalidToken,
		ErrRefreshTokenExpired, ErrAuthorizationHeaderMissing, ErrInvalidAuthorizationFormat,
		ErrInvalidID, ErrAccountNotFound, ErrAdminRequired, ErrInternalServer, ErrSystemBusy,
		ErrAccessDenied, ErrInvalidCredentials, ErrPasswordTooShort, ErrPasswordTooLong,
		ErrUsernameRequired, ErrUsernameInvalid, ErrNoFieldsToUpdate, ErrContentTooLong,
		ErrTooManyAttempts, ErrServiceUnavailable, ErrRequestBodyTooLarge,
		ErrCannotFollowSelf, ErrTargetAccountNotFound, ErrNotFollowing, ErrCannotMessageSelf,
		ErrReceiverNotFound, ErrReplyVideoMismatch,
		ErrVideoNotFound, ErrVideoUploadFailed, ErrTitleRequired, ErrVideoFileRequired,
		ErrCommentNotFound, ErrContentRequired, ErrReplyToNotFound,
		ErrLikeNotFound,
		ErrProductNotFound, ErrOrderNotFound, ErrInsufficientStock, ErrInvalidOrderTransition,
		ErrCannotBuyOwnProduct, ErrOrderAccessDenied,
		ErrGameNotFound, ErrGameTitleRequired, ErrGameFileRequired, ErrGamePackageInvalid,
		ErrInvalidFileType, ErrFileTooLarge,
		ErrInvalidTargetType, ErrReasonRequired, ErrDuplicateReport, ErrReportNotFound,
		ErrInvalidReviewAction,
	}
}

func TestEveryErrorHasUniqueCodeAndStatus(t *testing.T) {
	seen := make(map[string]bool)
	for _, err := range allErrors() {
		code := CodeOf(err)
		if code == "" {
			t.Errorf("%q has no code", err)
			continue
		}
		if seen[code] {
			t.Errorf("code %s is used by more than one error (second one: %q)", code, err)
		}
		seen[code] = true

		status := ClassifyHTTPStatus(err)
		switch status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusRequestEntityTooLarge:
		case http.StatusInternalServerError:
			// 只有明确表示服务端故障的错误才允许是 500
			if err != ErrInternalServer && err != ErrVideoUploadFailed {
				t.Errorf("%q maps to 500, give it a 4xx status", err)
			}
		default:
			t.Errorf("%q maps to unexpected status %d", err, status)
		}
	}

	// 状态码表里不应有没有任何错误在用的错误码
	for code := range statusByCode {
		if !seen[code] && code != CodeRecordNotFound {
			t.Errorf("statusByCode has an unused code %s", code)
		}
	}
}

// GORM 的“记录不存在”在业务里最常见，单独给它一个错误码。
func TestRecordNotFoundCode(t *testing.T) {
	wrapped := fmt.Errorf("find video: %w", gorm.ErrRecordNotFound)
	if got := CodeOf(wrapped); got != CodeRecordNotFound {
		t.Fatalf("CodeOf() = %q, want %q", got, CodeRecordNotFound)
	}
	if got := ClassifyHTTPStatus(wrapped); got != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", got)
	}
}

// “业务文案: 补充说明”是写给调用方看的，原样返回；链里一旦混入底层原因就只留业务文案。
func TestErrorResponse_KeepsClientFacingDetail(t *testing.T) {
	detailed := fmt.Errorf("%w: events 数量需在 1-120 之间", ErrValidation)
	if got := ErrorResponse(detailed); got["error"] != detailed.Error() || got["code"] != CodeValidation {
		t.Fatalf("ErrorResponse() = %v, want the detail message with code %s", got, CodeValidation)
	}

	cause := errors.New("redis: connection refused")
	withCause := fmt.Errorf("%w: %w", detailed, cause)
	if got := ErrorResponse(withCause); got["error"] != ErrValidation.Message {
		t.Fatalf("ErrorResponse() = %v, want only %q when an underlying cause is wrapped", got, ErrValidation.Message)
	}

	// 记录不存在时保留原始文案，不套用业务错误的固定文案
	if got := ErrorResponse(fmt.Errorf("find video: %w", gorm.ErrRecordNotFound)); got["error"] != "find video: record not found" || got["code"] != CodeRecordNotFound {
		t.Fatalf("ErrorResponse() = %v", got)
	}
}

func TestValidationCarriesReason(t *testing.T) {
	err := Validation("password must be at least 8 characters")
	if !errors.Is(err, ErrValidation) {
		t.Fatal("errors.Is(Validation(...), ErrValidation) = false, want true")
	}
	if got := ClassifyHTTPStatus(err); got != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", got)
	}
	if got := ErrorResponse(err); got["code"] != CodeValidation || got["error"] != "password must be at least 8 characters" {
		t.Fatalf("ErrorResponse() = %v", got)
	}
	// 反过来不成立：通用校验错误不等于某一条具体原因
	if errors.Is(ErrValidation, err) {
		t.Fatal("errors.Is(ErrValidation, specific) should be false")
	}
}

// 包装链：errors.Is、错误码、状态码、文案都能穿过包装拿到最里层的业务错误。
func TestWrapKeepsBusinessError(t *testing.T) {
	cause := errors.New("open uploads/x.mp4: permission denied")
	wrapped := fmt.Errorf("failed to save video: %w", fmt.Errorf("%w: %w", ErrInvalidFileType, cause))

	if !errors.Is(wrapped, ErrInvalidFileType) {
		t.Fatal("errors.Is(wrapped, ErrInvalidFileType) = false")
	}
	if !errors.Is(wrapped, cause) {
		t.Fatal("errors.Is(wrapped, cause) = false")
	}
	if got := CodeOf(wrapped); got != CodeInvalidFileType {
		t.Fatalf("CodeOf() = %q, want %q", got, CodeInvalidFileType)
	}
	if got := ClassifyHTTPStatus(wrapped); got != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", got)
	}
	want := gin.H{"error": ErrInvalidFileType.Message, "code": CodeInvalidFileType}
	if got := ErrorResponse(wrapped); got["error"] != want["error"] || got["code"] != want["code"] {
		t.Fatalf("ErrorResponse() = %v, want %v (internal cause must not leak)", got, want)
	}
}

// 未定义的错误没有错误码，按 500 处理，响应里也不编造错误码。
func TestUnknownError(t *testing.T) {
	err := errors.New("dial tcp 10.0.0.1:3306: connection refused")
	if got := CodeOf(err); got != "" {
		t.Fatalf("CodeOf() = %q, want empty", got)
	}
	if got := ClassifyHTTPStatus(err); got != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", got)
	}
	if got := ErrorResponse(err); got["code"] != nil {
		t.Fatalf("ErrorResponse() = %v, want no code", got)
	}
}
