// Package apierror 定义全部对外可见的业务错误。
//
// 每个错误带一个稳定的错误码（Code）。错误码是对外契约：前端按 code 分支，文案可以调整；
// HTTP 状态码由错误码决定，只在本包映射一次。
package apierror

import (
	"errors"
	"net/http"
	"strings"

	"feedsystem_video_go/internal/pkg/logger"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// 错误码
const (
	CodeUnauthorized        = "UNAUTHORIZED"
	CodeValidation          = "VALIDATION_ERROR"
	CodeUsernameTaken       = "USERNAME_TAKEN"
	CodeInvalidPassword     = "INVALID_PASSWORD"
	CodeInvalidToken        = "INVALID_TOKEN"
	CodeRefreshTokenExpired = "REFRESH_TOKEN_EXPIRED"
	CodeAuthHeaderMissing   = "AUTHORIZATION_HEADER_MISSING"
	CodeAuthHeaderInvalid   = "INVALID_AUTHORIZATION_FORMAT"
	CodeInvalidID           = "INVALID_ID"
	CodeAccountNotFound     = "ACCOUNT_NOT_FOUND"
	CodeAdminRequired       = "ADMIN_REQUIRED"
	CodeInternal            = "INTERNAL_SERVER_ERROR"
	CodeSystemBusy          = "SYSTEM_BUSY"
	CodeAccessDenied        = "ACCESS_DENIED"
	CodeInvalidCredentials  = "INVALID_CREDENTIALS"
	CodePasswordTooShort    = "PASSWORD_TOO_SHORT"
	CodePasswordTooLong     = "PASSWORD_TOO_LONG"
	CodeUsernameRequired    = "USERNAME_REQUIRED"
	CodeUsernameInvalid     = "USERNAME_INVALID"
	CodeNoFieldsToUpdate    = "NO_FIELDS_TO_UPDATE"
	CodeContentTooLong      = "CONTENT_TOO_LONG"
	CodeTooManyAttempts     = "TOO_MANY_ATTEMPTS"
	CodeServiceUnavailable  = "SERVICE_UNAVAILABLE"
	CodeRequestBodyTooLarge = "REQUEST_BODY_TOO_LARGE"

	CodeCannotFollowSelf      = "CANNOT_FOLLOW_SELF"
	CodeTargetAccountNotFound = "TARGET_ACCOUNT_NOT_FOUND"
	CodeNotFollowing          = "NOT_FOLLOWING"
	CodeCannotMessageSelf     = "CANNOT_MESSAGE_SELF"
	CodeReceiverNotFound      = "RECEIVER_NOT_FOUND"
	CodeReplyVideoMismatch    = "REPLY_VIDEO_MISMATCH"

	CodeVideoNotFound     = "VIDEO_NOT_FOUND"
	CodeVideoUploadFailed = "VIDEO_UPLOAD_FAILED"
	CodeTitleRequired     = "TITLE_REQUIRED"
	CodeVideoFileRequired = "VIDEO_FILE_REQUIRED"

	CodeCommentNotFound = "COMMENT_NOT_FOUND"
	CodeContentRequired = "CONTENT_REQUIRED"
	CodeReplyToNotFound = "REPLY_TO_NOT_FOUND"

	CodeLikeNotFound = "LIKE_NOT_FOUND"

	CodeProductNotFound        = "PRODUCT_NOT_FOUND"
	CodeOrderNotFound          = "ORDER_NOT_FOUND"
	CodeInsufficientStock      = "INSUFFICIENT_STOCK"
	CodeInvalidOrderTransition = "INVALID_ORDER_TRANSITION"
	CodeCannotBuyOwnProduct    = "CANNOT_BUY_OWN_PRODUCT"
	CodeOrderAccessDenied      = "ORDER_ACCESS_DENIED"

	CodeGameNotFound       = "GAME_NOT_FOUND"
	CodeGameTitleRequired  = "GAME_TITLE_REQUIRED"
	CodeGameFileRequired   = "GAME_FILE_REQUIRED"
	CodeGamePackageInvalid = "INVALID_GAME_PACKAGE"

	CodeInvalidFileType = "UNSUPPORTED_FILE_TYPE"
	CodeFileTooLarge    = "FILE_TOO_LARGE"

	CodeInvalidTargetType   = "INVALID_REPORT_TARGET_TYPE"
	CodeReasonRequired      = "REPORT_REASON_REQUIRED"
	CodeDuplicateReport     = "DUPLICATE_REPORT"
	CodeReportNotFound      = "REPORT_NOT_FOUND"
	CodeInvalidReviewAction = "INVALID_REVIEW_ACTION"

	CodeRecordNotFound = "NOT_FOUND"
)

// Error 是带错误码的业务错误。
type Error struct {
	Code    string
	Message string
	// specific 表示这是某个通用错误带具体原因的实例，例如 Validation("密码太短")。
	specific bool
}

func (e *Error) Error() string { return e.Message }

// Is 判断两个业务错误是否等价：
// 同码的通用错误互相等价（errors.Is(ErrInvalidFileType, ErrInvalidFileType)）；
// 带具体原因的实例只与自身等价，避免“通用校验错误”被当成某一条具体原因。
func (e *Error) Is(target error) bool {
	var t *Error
	if !errors.As(target, &t) {
		return false
	}
	if t.specific {
		return e == t
	}
	return e.Code == t.Code
}

func newErr(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Validation 返回带具体原因的校验错误；errors.Is(err, ErrValidation) 为 true。
func Validation(reason string) error {
	return &Error{Code: CodeValidation, Message: reason, specific: true}
}

// Wrap 用业务错误包装底层原因，保留 %w 链：errors.Is 和 CodeOf 都能穿过包装找到业务错误。

// 通用错误定义
var (
	ErrUnauthorized               = newErr(CodeUnauthorized, "unauthorized")
	ErrValidation                 = newErr(CodeValidation, "validation error")
	ErrUsernameTaken              = newErr(CodeUsernameTaken, "username already exists")
	ErrInvalidPassword            = newErr(CodeInvalidPassword, "invalid password")
	ErrInvalidToken               = newErr(CodeInvalidToken, "invalid token")
	ErrRefreshTokenExpired        = newErr(CodeRefreshTokenExpired, "refresh token expired")
	ErrAuthorizationHeaderMissing = newErr(CodeAuthHeaderMissing, "authorization header required")
	ErrInvalidAuthorizationFormat = newErr(CodeAuthHeaderInvalid, "invalid authorization format")
	ErrInvalidID                  = newErr(CodeInvalidID, "invalid id")
	ErrAccountNotFound            = newErr(CodeAccountNotFound, "account not found")
	ErrAdminRequired              = newErr(CodeAdminRequired, "admin privileges required")
	ErrInternalServer             = newErr(CodeInternal, "internal server error")
	ErrSystemBusy                 = newErr(CodeSystemBusy, "system busy, please retry")
	ErrAccessDenied               = newErr(CodeAccessDenied, "access denied")
	// 登录失败统一返回这一条，不区分“账号不存在”和“密码错误”，避免被用来枚举用户名
	ErrInvalidCredentials = newErr(CodeInvalidCredentials, "invalid username or password")
	ErrPasswordTooShort   = newErr(CodePasswordTooShort, "password must be at least 8 characters")
	ErrPasswordTooLong    = newErr(CodePasswordTooLong, "password must be at most 72 bytes")
	ErrUsernameRequired   = newErr(CodeUsernameRequired, "username is required")
	ErrUsernameInvalid    = newErr(CodeUsernameInvalid, "username must be 3-32 letters, digits, _ or -")
	ErrNoFieldsToUpdate   = newErr(CodeNoFieldsToUpdate, "no fields to update")
	ErrContentTooLong     = newErr(CodeContentTooLong, "content is too long")
	ErrTooManyAttempts    = newErr(CodeTooManyAttempts, "too many attempts, please retry later")
	// 依赖暂时不可用（如校验 token 的存储连不上）：返回 503 让客户端稍后重试，而不是当成登录失效
	ErrServiceUnavailable = newErr(CodeServiceUnavailable, "service temporarily unavailable, please retry")
	// 请求体超过路由上限（默认 1MB）：413 让客户端知道是体积问题，而不是字段格式
	ErrRequestBodyTooLarge = newErr(CodeRequestBodyTooLarge, "request body too large")
)

// 社交与私信相关错误
var (
	ErrCannotFollowSelf      = newErr(CodeCannotFollowSelf, "cannot follow yourself")
	ErrTargetAccountNotFound = newErr(CodeTargetAccountNotFound, "target account not found")
	ErrNotFollowing          = newErr(CodeNotFollowing, "not following this account")
	ErrCannotMessageSelf     = newErr(CodeCannotMessageSelf, "cannot send message to yourself")
	ErrReceiverNotFound      = newErr(CodeReceiverNotFound, "receiver not found")
	ErrReplyVideoMismatch    = newErr(CodeReplyVideoMismatch, "reply target belongs to another video")
)

// 视频相关错误
var (
	ErrVideoNotFound     = newErr(CodeVideoNotFound, "video not found")
	ErrVideoUploadFailed = newErr(CodeVideoUploadFailed, "video upload failed")
	ErrTitleRequired     = newErr(CodeTitleRequired, "title is required")
	ErrVideoFileRequired = newErr(CodeVideoFileRequired, "video file is required")
)

// 评论相关错误
var (
	ErrCommentNotFound = newErr(CodeCommentNotFound, "comment not found")
	ErrContentRequired = newErr(CodeContentRequired, "content is required")
	ErrReplyToNotFound = newErr(CodeReplyToNotFound, "reply_to comment not found")
)

// 点赞相关错误
var (
	ErrLikeNotFound = newErr(CodeLikeNotFound, "like not found")
)

// 商城相关错误
var (
	ErrProductNotFound        = newErr(CodeProductNotFound, "product not found")
	ErrOrderNotFound          = newErr(CodeOrderNotFound, "order not found")
	ErrInsufficientStock      = newErr(CodeInsufficientStock, "insufficient stock")
	ErrInvalidOrderTransition = newErr(CodeInvalidOrderTransition, "invalid order state transition")
	ErrCannotBuyOwnProduct    = newErr(CodeCannotBuyOwnProduct, "cannot purchase own product")
	ErrOrderAccessDenied      = newErr(CodeOrderAccessDenied, "order access denied")
)

// 小游戏相关错误
var (
	ErrGameNotFound       = newErr(CodeGameNotFound, "game not found")
	ErrGameTitleRequired  = newErr(CodeGameTitleRequired, "title is required")
	ErrGameFileRequired   = newErr(CodeGameFileRequired, "game file is required")
	ErrGamePackageInvalid = newErr(CodeGamePackageInvalid, "invalid game package")
)

// 上传相关错误
var (
	ErrInvalidFileType = newErr(CodeInvalidFileType, "unsupported file type")
	ErrFileTooLarge    = newErr(CodeFileTooLarge, "file too large")
)

// 审核/举报相关错误
var (
	ErrInvalidTargetType   = newErr(CodeInvalidTargetType, "invalid report target type")
	ErrReasonRequired      = newErr(CodeReasonRequired, "report reason is required")
	ErrDuplicateReport     = newErr(CodeDuplicateReport, "duplicate report already exists")
	ErrReportNotFound      = newErr(CodeReportNotFound, "report not found")
	ErrInvalidReviewAction = newErr(CodeInvalidReviewAction, "invalid review action")
)

// statusByCode 是错误码到 HTTP 状态码的唯一映射。新增错误码时必须在这里登记。
var statusByCode = map[string]int{
	CodeUnauthorized:        http.StatusUnauthorized,
	CodeInvalidToken:        http.StatusUnauthorized,
	CodeRefreshTokenExpired: http.StatusUnauthorized,
	CodeAuthHeaderMissing:   http.StatusUnauthorized,
	CodeAuthHeaderInvalid:   http.StatusUnauthorized,
	CodeInvalidCredentials:  http.StatusUnauthorized,

	CodeValidation:          http.StatusBadRequest,
	CodeInvalidPassword:     http.StatusBadRequest,
	CodePasswordTooShort:    http.StatusBadRequest,
	CodePasswordTooLong:     http.StatusBadRequest,
	CodeUsernameRequired:    http.StatusBadRequest,
	CodeUsernameInvalid:     http.StatusBadRequest,
	CodeNoFieldsToUpdate:    http.StatusBadRequest,
	CodeContentTooLong:      http.StatusBadRequest,
	CodeCannotFollowSelf:    http.StatusBadRequest,
	CodeCannotMessageSelf:   http.StatusBadRequest,
	CodeReplyVideoMismatch:  http.StatusBadRequest,
	CodeContentRequired:     http.StatusBadRequest,
	CodeTitleRequired:       http.StatusBadRequest,
	CodeVideoFileRequired:   http.StatusBadRequest,
	CodeInvalidID:           http.StatusBadRequest,
	CodeInvalidFileType:     http.StatusBadRequest,
	CodeFileTooLarge:        http.StatusBadRequest,
	CodeGameTitleRequired:   http.StatusBadRequest,
	CodeGameFileRequired:    http.StatusBadRequest,
	CodeGamePackageInvalid:  http.StatusBadRequest,
	CodeCannotBuyOwnProduct: http.StatusBadRequest,
	CodeInvalidTargetType:   http.StatusBadRequest,
	CodeReasonRequired:      http.StatusBadRequest,
	CodeInvalidReviewAction: http.StatusBadRequest,

	CodeUsernameTaken:          http.StatusConflict,
	CodeInsufficientStock:      http.StatusConflict,
	CodeInvalidOrderTransition: http.StatusConflict,
	CodeDuplicateReport:        http.StatusConflict,

	CodeAccessDenied:      http.StatusForbidden,
	CodeOrderAccessDenied: http.StatusForbidden,
	CodeAdminRequired:     http.StatusForbidden,

	CodeVideoNotFound:         http.StatusNotFound,
	CodeCommentNotFound:       http.StatusNotFound,
	CodeReplyToNotFound:       http.StatusNotFound,
	CodeLikeNotFound:          http.StatusNotFound,
	CodeAccountNotFound:       http.StatusNotFound,
	CodeProductNotFound:       http.StatusNotFound,
	CodeOrderNotFound:         http.StatusNotFound,
	CodeReportNotFound:        http.StatusNotFound,
	CodeTargetAccountNotFound: http.StatusNotFound,
	CodeReceiverNotFound:      http.StatusNotFound,
	CodeNotFollowing:          http.StatusNotFound,
	CodeGameNotFound:          http.StatusNotFound,
	CodeRecordNotFound:        http.StatusNotFound,

	CodeSystemBusy:      http.StatusTooManyRequests,
	CodeTooManyAttempts: http.StatusTooManyRequests,

	CodeServiceUnavailable:  http.StatusServiceUnavailable,
	CodeRequestBodyTooLarge: http.StatusRequestEntityTooLarge,

	CodeInternal:          http.StatusInternalServerError,
	CodeVideoUploadFailed: http.StatusInternalServerError,
}

// ClassifyHTTPStatus 根据错误类型返回对应的 HTTP 状态码。
// 未定义错误码的错误一律按 500 处理。
func ClassifyHTTPStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if status, ok := statusByCode[CodeOf(err)]; ok {
		return status
	}
	return http.StatusInternalServerError
}

// CodeOf 返回错误链里最里层的业务错误码；没有已定义的错误时返回空串。
func CodeOf(err error) string {
	var code string
	walk(err, func(e error) {
		var biz *Error
		if errors.As(e, &biz) {
			code = biz.Code
		}
		if errors.Is(e, gorm.ErrRecordNotFound) {
			code = CodeRecordNotFound
		}
	})
	return code
}

// walk 沿 Unwrap 链访问每个节点，支持 fmt.Errorf 的多个 %w。
func walk(err error, visit func(error)) {
	if err == nil {
		return
	}
	visit(err)
	switch x := err.(type) {
	case interface{ Unwrap() error }:
		walk(x.Unwrap(), visit)
	case interface{ Unwrap() []error }:
		for _, child := range x.Unwrap() {
			walk(child, visit)
		}
	}
}

// ErrorResponse 统一错误响应。
// 被包装过的业务错误只返回已定义的文案：内部上下文（例如前缀 "failed to save video:"）
// 和包在里面的底层原因都留在日志里。唯一例外是“业务文案: 补充说明”这种写给调用方看的后缀说明。
func ErrorResponse(err error) gin.H {
	if err == nil {
		return gin.H{"error": "no error"}
	}
	code := CodeOf(err)
	if code == "" {
		return gin.H{"error": err.Error()}
	}
	if code == CodeRecordNotFound {
		return gin.H{"error": err.Error(), "code": code}
	}

	// 找到最里层那个带该错误码的业务错误；链里一旦出现非业务错误（底层原因），就不外露任何补充说明
	var biz *Error
	hasCause := false
	walk(err, func(e error) {
		var candidate *Error
		if errors.As(e, &candidate) && candidate.Code == code {
			if biz == nil || candidate != biz {
				biz = candidate
			}
			return
		}
		if e != err {
			hasCause = true
		}
	})
	message := biz.Message
	if detail, ok := strings.CutPrefix(err.Error(), biz.Message+": "); ok && !hasCause {
		message = biz.Message + ": " + detail
	}
	return gin.H{"error": message, "code": code}
}

// AbortWithError 统一错误处理，直接中止请求并返回错误响应
func AbortWithError(c *gin.Context, err error) {
	if err == nil {
		c.AbortWithStatusJSON(http.StatusOK, gin.H{"error": "no error"})
		return
	}
	status := ClassifyHTTPStatus(err)
	if status == http.StatusInternalServerError {
		logger.Error("apierror", "internal error: %v", err)
		c.AbortWithStatusJSON(status, gin.H{
			"error": ErrInternalServer.Message,
			"code":  CodeInternal,
		})
		return
	}
	c.AbortWithStatusJSON(status, ErrorResponse(err))
}
