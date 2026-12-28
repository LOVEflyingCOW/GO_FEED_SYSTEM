package apierror

import (
	"errors"
	"net/http"

	"feedsystem_video_go/internal/pkg/logger"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// 通用错误定义
var (
	ErrUnauthorized               = errors.New("unauthorized")
	ErrValidation                 = errors.New("validation error")
	ErrUsernameTaken              = errors.New("username already exists")
	ErrInvalidPassword            = errors.New("invalid password")
	ErrInvalidToken               = errors.New("invalid token")
	ErrRefreshTokenExpired        = errors.New("refresh token expired")
	ErrAuthorizationHeaderMissing = errors.New("authorization header required")
	ErrInvalidAuthorizationFormat = errors.New("invalid authorization format")
	ErrInvalidID                  = errors.New("invalid id")
	ErrAccountNotFound            = errors.New("account not found")
	ErrAdminRequired              = errors.New("admin privileges required")
	ErrInternalServer             = errors.New("internal server error")
	ErrSystemBusy                 = errors.New("system busy, please retry")
	ErrAccessDenied               = errors.New("access denied")
	// 登录失败统一返回这一条，不区分“账号不存在”和“密码错误”，避免被用来枚举用户名
	ErrInvalidCredentials         = errors.New("invalid username or password")
	ErrPasswordTooShort           = errors.New("password must be at least 8 characters")
	ErrPasswordTooLong            = errors.New("password must be at most 72 bytes")
	ErrUsernameRequired           = errors.New("username is required")
	ErrUsernameInvalid            = errors.New("username must be 3-32 letters, digits, _ or -")
	ErrNoFieldsToUpdate           = errors.New("no fields to update")
	ErrContentTooLong             = errors.New("content is too long")
	ErrTooManyAttempts            = errors.New("too many attempts, please retry later")
)

// 社交与私信相关错误
var (
	ErrCannotFollowSelf    = errors.New("cannot follow yourself")
	ErrTargetAccountNotFound = errors.New("target account not found")
	ErrNotFollowing        = errors.New("not following this account")
	ErrCannotMessageSelf   = errors.New("cannot send message to yourself")
	ErrReceiverNotFound    = errors.New("receiver not found")
	ErrReplyVideoMismatch  = errors.New("reply target belongs to another video")
)

// 视频相关错误
var (
	ErrVideoNotFound     = errors.New("video not found")
	ErrVideoUploadFailed = errors.New("video upload failed")
	ErrTitleRequired     = errors.New("title is required")
	ErrVideoFileRequired = errors.New("video file is required")
)

// 评论相关错误
var (
	ErrCommentNotFound = errors.New("comment not found")
	ErrContentRequired = errors.New("content is required")
	ErrReplyToNotFound = errors.New("reply_to comment not found")
)

// 点赞相关错误
var (
	ErrLikeNotFound = errors.New("like not found")
)

// 商城相关错误
var (
	ErrProductNotFound        = errors.New("product not found")
	ErrOrderNotFound          = errors.New("order not found")
	ErrInsufficientStock      = errors.New("insufficient stock")
	ErrInvalidOrderTransition = errors.New("invalid order state transition")
	ErrCannotBuyOwnProduct    = errors.New("cannot purchase own product")
	ErrOrderAccessDenied      = errors.New("order access denied")
)

// 小游戏相关错误
var (
	ErrGameNotFound       = errors.New("game not found")
	ErrGameTitleRequired  = errors.New("title is required")
	ErrGameFileRequired   = errors.New("game file is required")
	ErrGamePackageInvalid = errors.New("invalid game package")
)

// 上传相关错误
var (
	ErrInvalidFileType = errors.New("unsupported file type")
	ErrFileTooLarge    = errors.New("file too large")
)

// 审核/举报相关错误
var (
	ErrInvalidTargetType   = errors.New("invalid report target type")
	ErrReasonRequired      = errors.New("report reason is required")
	ErrDuplicateReport     = errors.New("duplicate report already exists")
	ErrReportNotFound      = errors.New("report not found")
	ErrInvalidReviewAction = errors.New("invalid review action")
)

// ClassifyHTTPStatus 根据错误类型返回对应的 HTTP 状态码
func ClassifyHTTPStatus(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, ErrUnauthorized), errors.Is(err, ErrInvalidToken),
		errors.Is(err, ErrInvalidCredentials),
		errors.Is(err, ErrAuthorizationHeaderMissing), errors.Is(err, ErrInvalidAuthorizationFormat):
		return http.StatusUnauthorized
	case errors.Is(err, ErrValidation), errors.Is(err, ErrInvalidPassword),
		errors.Is(err, ErrPasswordTooShort), errors.Is(err, ErrPasswordTooLong),
		errors.Is(err, ErrUsernameRequired), errors.Is(err, ErrUsernameInvalid),
		errors.Is(err, ErrNoFieldsToUpdate), errors.Is(err, ErrContentTooLong),
		errors.Is(err, ErrCannotFollowSelf), errors.Is(err, ErrCannotMessageSelf),
		errors.Is(err, ErrReplyVideoMismatch),
		errors.Is(err, ErrContentRequired), errors.Is(err, ErrTitleRequired),
		errors.Is(err, ErrVideoFileRequired), errors.Is(err, ErrInvalidID),
		errors.Is(err, ErrInvalidFileType), errors.Is(err, ErrFileTooLarge),
		errors.Is(err, ErrGameTitleRequired), errors.Is(err, ErrGameFileRequired),
		errors.Is(err, ErrGamePackageInvalid),
		errors.Is(err, ErrCannotBuyOwnProduct):
		return http.StatusBadRequest
	case errors.Is(err, ErrUsernameTaken), errors.Is(err, ErrInsufficientStock),
		errors.Is(err, ErrInvalidOrderTransition):
		return http.StatusConflict
	case errors.Is(err, ErrOrderAccessDenied), errors.Is(err, ErrAccessDenied):
		return http.StatusForbidden
	case errors.Is(err, ErrAdminRequired):
		return http.StatusForbidden
	case errors.Is(err, ErrVideoNotFound), errors.Is(err, ErrCommentNotFound),
		errors.Is(err, ErrReplyToNotFound), errors.Is(err, ErrLikeNotFound),
		errors.Is(err, ErrAccountNotFound), errors.Is(err, ErrProductNotFound),
		errors.Is(err, ErrOrderNotFound), errors.Is(err, ErrReportNotFound),
		errors.Is(err, ErrTargetAccountNotFound), errors.Is(err, ErrReceiverNotFound),
		errors.Is(err, ErrNotFollowing),
		errors.Is(err, gorm.ErrRecordNotFound):
		return http.StatusNotFound
	case errors.Is(err, ErrSystemBusy), errors.Is(err, ErrTooManyAttempts):
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

// ErrorResponse 统一错误响应。
// 被包装过的业务错误只返回最里层那句已定义的文案：内部上下文（例如 "failed to save video:"）留在日志里。
func ErrorResponse(err error) gin.H {
	if err == nil {
		return gin.H{"error": "no error"}
	}
	// 从外往里逐层解包，一路记下最里层的那个已识别错误
	message := err.Error()
	for inner := err; inner != nil; inner = errors.Unwrap(inner) {
		if ClassifyHTTPStatus(inner) != http.StatusInternalServerError {
			message = inner.Error()
		}
	}
	return gin.H{"error": message}
}

// AbortWithError 统一错误处理，直接中止请求并返回错误响应
func AbortWithError(c *gin.Context, err error) {
	status := ClassifyHTTPStatus(err)
	if err == nil {
		c.AbortWithStatusJSON(status, gin.H{"error": "no error"})
		return
	}
	if status == http.StatusInternalServerError {
		logger.Error("apierror", "internal error: %v", err)
		c.AbortWithStatusJSON(status, gin.H{"error": ErrInternalServer.Error()})
		return
	}
	c.AbortWithStatusJSON(status, ErrorResponse(err))
}
