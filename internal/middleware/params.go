package middleware

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"

	"feedsystem_video_go/internal/apierror"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// IDParam 读取路径里的正整数参数（ID 从 1 开始）；缺失或非法时以 400 结束请求并返回 false。
// 调用方写成：id, ok := middleware.IDParam(c, "id"); if !ok { return }
func IDParam(c *gin.Context, name string) (uint, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(c.Param(name)), 10, 64)
	if err != nil || value == 0 {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return 0, false
	}
	return uint(value), true
}

// IDQuery 同 IDParam，读取的是必填的 query 参数。
func IDQuery(c *gin.Context, name string) (uint, bool) {
	value, err := strconv.ParseUint(strings.TrimSpace(c.Query(name)), 10, 64)
	if err != nil || value == 0 {
		apierror.AbortWithError(c, apierror.Validation(name+" must be a positive integer"))
		return 0, false
	}
	return uint(value), true
}

// IntQuery 读取整数形式的 query 参数；缺失或非法时返回默认值。
func IntQuery(c *gin.Context, name string, defaultValue int) int {
	value, err := strconv.Atoi(strings.TrimSpace(c.Query(name)))
	if err != nil {
		return defaultValue
	}
	return value
}

// Int64Query 同 IntQuery，用于 64 位整数（如游标）。
func Int64Query(c *gin.Context, name string, defaultValue int64) int64 {
	value, err := strconv.ParseInt(strings.TrimSpace(c.Query(name)), 10, 64)
	if err != nil {
		return defaultValue
	}
	return value
}

// PageParams 读取 page / limit 两个分页参数；缺失或非法时用默认值，limit 限制在 [1, maxLimit]。
func PageParams(c *gin.Context, defaultLimit, maxLimit int) (page, limit int) {
	page = IntQuery(c, "page", 1)
	limit = IntQuery(c, "limit", defaultLimit)
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxLimit {
		limit = defaultLimit
	}
	return page, limit
}

// BindJSON 解析并校验 JSON 请求体；失败时以 400 结束请求并返回 false。
// 校验规则来自结构体上的 binding 标签，错误文案用 JSON 字段名指出第一个不合法的字段。
func BindJSON(c *gin.Context, obj interface{}) bool {
	if err := c.ShouldBindJSON(obj); err != nil {
		if IsBodyTooLarge(err) {
			apierror.AbortWithError(c, apierror.ErrRequestBodyTooLarge)
			return false
		}
		apierror.AbortWithError(c, apierror.Validation(describeBinding(err, jsonNames(obj))))
		return false
	}
	return true
}

// jsonNames 返回结构体字段名到 JSON 字段名的映射（只看顶层字段），校验错误里要用调用方看到的字段名。
func jsonNames(obj interface{}) map[string]string {
	names := make(map[string]string)
	typ := reflect.TypeOf(obj)
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ == nil || typ.Kind() != reflect.Struct {
		return names
	}
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := strings.SplitN(field.Tag.Get("json"), ",", 2)[0]
		if name == "" || name == "-" {
			name = field.Name
		}
		names[field.Name] = name
	}
	return names
}

// describeBinding 把请求体解析错误翻译成给调用方看的文案。
func describeBinding(err error, jsonNames map[string]string) string {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "request body is required"
	}

	var validationErrors validator.ValidationErrors
	if errors.As(err, &validationErrors) && len(validationErrors) > 0 {
		field := validationErrors[0]
		// 嵌套字段的 namespace 形如 "Items[0].Quantity"，取最后一段
		parts := strings.Split(field.Namespace(), ".")
		fieldName := parts[len(parts)-1]
		if name, ok := jsonNames[fieldName]; ok {
			fieldName = name
		}
		switch field.Tag() {
		case "required", "required_with", "required_without":
			return fieldName + " is required"
		case "min":
			return fmt.Sprintf("%s must be at least %s", fieldName, field.Param())
		case "max":
			return fmt.Sprintf("%s must be at most %s", fieldName, field.Param())
		case "oneof":
			return fmt.Sprintf("%s must be one of %s", fieldName, field.Param())
		case "gt":
			return fmt.Sprintf("%s must be greater than %s", fieldName, field.Param())
		case "gte":
			return fmt.Sprintf("%s must be at least %s", fieldName, field.Param())
		case "email":
			return fieldName + " must be an email address"
		case "url":
			return fieldName + " must be a URL"
		default:
			return fmt.Sprintf("%s failed validation (%s)", fieldName, field.Tag())
		}
	}
	return "invalid request body"
}
