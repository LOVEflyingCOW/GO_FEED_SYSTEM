package apierror

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestClassifyHTTPStatus_Nil(t *testing.T) {
	assert.Equal(t, http.StatusOK, ClassifyHTTPStatus(nil))
}

func TestClassifyHTTPStatus_UnauthorizedGroup(t *testing.T) {
	unauthErrs := []error{
		ErrUnauthorized,
		ErrInvalidToken,
		ErrAuthorizationHeaderMissing,
		ErrInvalidAuthorizationFormat,
	}
	for _, err := range unauthErrs {
		assert.Equal(t, http.StatusUnauthorized, ClassifyHTTPStatus(err))
	}
}

func TestClassifyHTTPStatus_BadRequestGroup(t *testing.T) {
	badReqErrs := []error{
		ErrValidation,
		ErrInvalidPassword,
		ErrContentRequired,
		ErrTitleRequired,
		ErrVideoFileRequired,
		ErrInvalidID,
	}
	for _, err := range badReqErrs {
		assert.Equal(t, http.StatusBadRequest, ClassifyHTTPStatus(err))
	}
}

func TestClassifyHTTPStatus_Conflict(t *testing.T) {
	assert.Equal(t, http.StatusConflict, ClassifyHTTPStatus(ErrUsernameTaken))
}

func TestClassifyHTTPStatus_NotFoundGroup(t *testing.T) {
	notFoundErrs := []error{
		ErrVideoNotFound,
		ErrCommentNotFound,
		ErrReplyToNotFound,
		ErrLikeNotFound,
		ErrAccountNotFound,
		gorm.ErrRecordNotFound,
	}
	for _, err := range notFoundErrs {
		assert.Equal(t, http.StatusNotFound, ClassifyHTTPStatus(err))
	}
}

func TestClassifyHTTPStatus_DefaultInternal(t *testing.T) {
	assert.Equal(t, http.StatusInternalServerError, ClassifyHTTPStatus(errors.New("some db connection lost")))
	assert.Equal(t, http.StatusInternalServerError, ClassifyHTTPStatus(ErrInternalServer))
}

func TestClassifyHTTPStatus_Wrapped(t *testing.T) {
	assert.Equal(t, http.StatusNotFound, ClassifyHTTPStatus(errors.Join(ErrVideoNotFound)))
}

func TestErrorResponse_ConstructsMap(t *testing.T) {
	resp := ErrorResponse(ErrVideoNotFound)
	assert.Equal(t, "video not found", resp["error"])
}

func TestErrorResponse_NilSafe(t *testing.T) {
	// Calling with nil error — should not panic
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("ErrorResponse(nil) panicked: %v", r)
		}
	}()
	_ = ErrorResponse(nil)
}

func TestAbortWithError_NotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/test", func(c *gin.Context) {
		AbortWithError(c, ErrVideoNotFound)
	})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/test", nil)
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), "video not found")
}

func TestAbortWithError_BadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/bad", func(c *gin.Context) {
		AbortWithError(c, ErrInvalidPassword)
	})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("GET", "/bad", nil)
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestAbortWithError_Conflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/conflict", func(c *gin.Context) {
		AbortWithError(c, ErrUsernameTaken)
	})

	w := httptest.NewRecorder()
	req, _ := http.NewRequest("POST", "/conflict", nil)
	router.ServeHTTP(w, req)
	assert.Equal(t, http.StatusConflict, w.Code)
}

func TestErrorConstants_NonNil(t *testing.T) {
	constants := []error{
		ErrUnauthorized,
		ErrValidation,
		ErrUsernameTaken,
		ErrInvalidPassword,
		ErrInvalidToken,
		ErrRefreshTokenExpired,
		ErrAuthorizationHeaderMissing,
		ErrInvalidAuthorizationFormat,
		ErrInvalidID,
		ErrAccountNotFound,
		ErrInternalServer,
		ErrVideoNotFound,
		ErrVideoUploadFailed,
		ErrTitleRequired,
		ErrVideoFileRequired,
		ErrCommentNotFound,
		ErrContentRequired,
		ErrReplyToNotFound,
		ErrLikeNotFound,
	}
	for _, e := range constants {
		assert.NotNil(t, e)
		assert.NotEmpty(t, e.Error())
	}
}
