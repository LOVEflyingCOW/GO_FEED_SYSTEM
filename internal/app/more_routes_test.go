package app_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"feedsystem_video_go/internal/account"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 管理员账号：先注册再直接把角色改成 admin，之后登录拿到的 token 才带 admin 角色。
func (h *harness) registerAdmin(username string) string {
	h.t.Helper()
	h.register(username)
	require.NoError(h.t, h.db.DB.Model(&account.Account{}).Where("username = ?", username).Update("role", "admin").Error)
	return h.login2(username, "password123")
}

// ---- 商城 ----

func TestMallRoutes(t *testing.T) {
	h := newHarness(t)
	sellerToken, _ := h.register("seller")
	buyerToken, _ := h.register("buyer")

	// 未登录
	for _, r := range []struct{ method, path string }{{"POST", "/api/v1/mall/products"}, {"GET", "/api/v1/mall/my/products"}, {"POST", "/api/v1/mall/orders"}} {
		assert.Equal(t, 401, h.do(r.method, r.path, "", nil).status, r.path)
	}
	// 校验：标题必填、价格不能为负、库存不能为负
	assert.Equal(t, 400, h.do("POST", "/api/v1/mall/products", sellerToken, map[string]interface{}{"title": "", "price": 10, "stock": 1}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/mall/products", sellerToken, map[string]interface{}{"title": "x", "price": -1, "stock": 1}).status)

	created := h.do("POST", "/api/v1/mall/products", sellerToken, map[string]interface{}{"title": "键盘", "description": "机械键盘", "price": 19900, "stock": 2})
	require.Equal(t, 200, created.status, created.raw)
	productID := uint(created.body["id"].(float64))
	require.NotZero(t, productID)

	list := h.do("GET", "/api/v1/mall/products?page=1&limit=10", "", nil)
	assert.Equal(t, 200, list.status)
	assert.Equal(t, float64(1), list.body["total"])
	myProducts := h.do("GET", "/api/v1/mall/my/products?page=1&limit=10", sellerToken, nil)
	assert.Equal(t, 200, myProducts.status, myProducts.raw)
	assert.Equal(t, float64(1), myProducts.body["total"], "the seller sees their own product including off-sale ones")

	// 手动触发超时关单只允许管理员；没有超时订单时关闭 0 笔
	assert.Equal(t, 403, h.do("POST", "/api/v1/mall/close-timeout-orders", buyerToken, nil).status)
	admin := h.registerAdmin("mall_admin")
	closed := h.do("POST", "/api/v1/mall/close-timeout-orders", admin, nil)
	assert.Equal(t, 200, closed.status, closed.raw)
	assert.Equal(t, float64(0), closed.body["closed"])
	detail := h.do("GET", fmt.Sprintf("/api/v1/mall/products/%d", productID), "", nil)
	assert.Equal(t, 200, detail.status)
	assert.Equal(t, "键盘", detail.body["title"])
	assert.Equal(t, 404, h.do("GET", "/api/v1/mall/products/9999", "", nil).status)
	assert.Equal(t, 400, h.do("GET", "/api/v1/mall/products/abc", "", nil).status)
	// 不在售的商品不出现在列表里，但详情仍可查
	updated := h.do("PUT", fmt.Sprintf("/api/v1/mall/products/%d", productID), sellerToken, map[string]interface{}{"status": "off_sale", "stock": 5})
	require.Equal(t, 200, updated.status, updated.raw)
	assert.Equal(t, float64(0), h.do("GET", "/api/v1/mall/products", "", nil).body["total"])
	assert.Equal(t, 400, h.do("PUT", fmt.Sprintf("/api/v1/mall/products/%d", productID), sellerToken, map[string]interface{}{"status": "weird"}).status)
	// 非卖家编辑：对外不暴露商品是否存在，直接 404
	assert.Equal(t, 404, h.do("PUT", fmt.Sprintf("/api/v1/mall/products/%d", productID), buyerToken, map[string]interface{}{"status": "on_sale"}).status)
	// 重新上架
	assert.Equal(t, 200, h.do("PUT", fmt.Sprintf("/api/v1/mall/products/%d", productID), sellerToken, map[string]interface{}{"status": "on_sale"}).status)

	// 下单：校验、幂等、库存
	assert.Equal(t, 400, h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 0, "idempotency_key": "k1"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 1}).status, "idempotency key required")
	assert.Equal(t, 400, h.do("POST", "/api/v1/mall/orders", sellerToken, map[string]interface{}{"product_id": productID, "quantity": 1, "idempotency_key": "self"}).status, "cannot buy own product")

	order := h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 1, "idempotency_key": "order-1"})
	require.Equal(t, 200, order.status, order.raw)
	orderID := uint(order.body["id"].(float64))
	assert.Equal(t, "pending_payment", order.body["status"])
	assert.Equal(t, float64(19900), order.body["total_amount"])

	// 同一个幂等键再提交返回同一笔订单，不会重复扣库存
	replay := h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 1, "idempotency_key": "order-1"})
	require.Equal(t, 200, replay.status, replay.raw)
	assert.Equal(t, float64(orderID), replay.body["id"])

	// 超过库存：库存 5，前面占了 1，再买 10 失败
	assert.Equal(t, 409, h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 10, "idempotency_key": "order-2"}).status)

	// 卖家看销售订单，买家看购买订单；别人不能看这笔订单
	mine := h.do("GET", "/api/v1/mall/my/orders", buyerToken, nil)
	assert.Equal(t, 200, mine.status)
	assert.Equal(t, float64(1), mine.body["total"])
	sales := h.do("GET", "/api/v1/mall/sales/orders", sellerToken, nil)
	assert.Equal(t, float64(1), sales.body["total"])
	assert.Equal(t, 200, h.do("GET", fmt.Sprintf("/api/v1/mall/orders/%d", orderID), buyerToken, nil).status)
	assert.Equal(t, 404, h.do("GET", "/api/v1/mall/orders/9999", buyerToken, nil).status)

	// 支付：待支付 → 已支付；再支付一次 409
	paid := h.do("POST", fmt.Sprintf("/api/v1/mall/orders/%d/pay", orderID), buyerToken, nil)
	require.Equal(t, 200, paid.status, paid.raw)
	assert.Equal(t, "paid", paid.body["status"])
	assert.Equal(t, 409, h.do("POST", fmt.Sprintf("/api/v1/mall/orders/%d/pay", orderID), buyerToken, nil).status)
	assert.Equal(t, 409, h.do("POST", fmt.Sprintf("/api/v1/mall/orders/%d/cancel", orderID), buyerToken, nil).status, "paid orders cannot be cancelled")

	// 再下一单并取消：取消后库存回补
	second := h.do("POST", "/api/v1/mall/orders", buyerToken, map[string]interface{}{"product_id": productID, "quantity": 1, "idempotency_key": "order-3"})
	require.Equal(t, 200, second.status, second.raw)
	secondID := uint(second.body["id"].(float64))
	cancelled := h.do("POST", fmt.Sprintf("/api/v1/mall/orders/%d/cancel", secondID), buyerToken, nil)
	require.Equal(t, 200, cancelled.status, cancelled.raw)
	assert.Equal(t, "cancelled", cancelled.body["status"])
	after := h.do("GET", fmt.Sprintf("/api/v1/mall/products/%d", productID), "", nil)
	assert.Equal(t, float64(4), after.body["stock"], "stock is returned after cancellation")
}

// ---- 小游戏 ----

func TestGameRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("gamer")

	// 内置的贪吃蛇游戏在启动时写入
	list := h.do("GET", "/api/v1/game/list", "", nil)
	require.Equal(t, 200, list.status, list.raw)
	games := list.body["games"].([]interface{})
	require.NotEmpty(t, games)
	gameID := uint(games[0].(map[string]interface{})["id"].(float64))

	detail := h.do("GET", fmt.Sprintf("/api/v1/game/%d", gameID), "", nil)
	assert.Equal(t, 200, detail.status)
	assert.Equal(t, 404, h.do("GET", "/api/v1/game/9999", "", nil).status)
	assert.Equal(t, 400, h.do("GET", "/api/v1/game/abc", "", nil).status)

	assert.Equal(t, 200, h.do("POST", fmt.Sprintf("/api/v1/game/%d/play", gameID), token, nil).status)
	assert.Equal(t, 401, h.do("POST", fmt.Sprintf("/api/v1/game/%d/score", gameID), "", map[string]interface{}{"score": 10}).status)
	assert.Equal(t, 400, h.do("POST", fmt.Sprintf("/api/v1/game/%d/score", gameID), token, map[string]interface{}{"score": -1}).status)
	// 排行榜依赖 Redis；本测试环境没有 Redis，提交分数返回 503、榜单为空而不是崩溃
	scored := h.do("POST", fmt.Sprintf("/api/v1/game/%d/score", gameID), token, map[string]interface{}{"score": 42})
	assert.Equal(t, 503, scored.status, scored.raw)
	assert.Equal(t, "SERVICE_UNAVAILABLE", scored.body["code"])
	leaderboard := h.do("GET", fmt.Sprintf("/api/v1/game/%d/leaderboard?limit=10", gameID), "", nil)
	assert.Equal(t, 200, leaderboard.status)
	assert.Empty(t, leaderboard.body["leaderboard"])

	// 上传：未登录 401；缺文件 400；合法的 zip 包可以上传，之后出现在“我的游戏”里
	assert.Equal(t, 401, h.do("POST", "/api/v1/game/upload", "", map[string]string{"title": "x"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/game/upload", token, map[string]string{"title": "no file"}).status)
	uploaded := uploadGame(h, token)
	require.Equal(t, 200, uploaded.status, uploaded.raw)
	uploadedID := uint(uploaded.body["game_id"].(float64))
	assert.Contains(t, uploaded.body["play_url"], "/index.html")
	mine := h.do("GET", "/api/v1/game/my/list", token, nil)
	assert.Equal(t, 200, mine.status)
	assert.GreaterOrEqual(t, mine.body["total"], float64(1))

	// 删除：别人不能删，作者能删，删掉后 404
	other, _ := h.register("someone_else")
	assert.Equal(t, 403, h.do("DELETE", fmt.Sprintf("/api/v1/game/%d", uploadedID), other, nil).status)
	assert.Equal(t, 200, h.do("DELETE", fmt.Sprintf("/api/v1/game/%d", uploadedID), token, nil).status)
	assert.Equal(t, 404, h.do("GET", fmt.Sprintf("/api/v1/game/%d", uploadedID), "", nil).status)
}

// ---- 举报与审核 ----

func TestModerationRoutes(t *testing.T) {
	h := newHarness(t)
	author, _ := h.register("author")
	reporter, _ := h.register("reporter")
	admin := h.registerAdmin("boss")
	_ = admin

	videoID := h.seedVideo(author)

	assert.Equal(t, 401, h.do("POST", "/api/v1/moderation/reports", "", map[string]interface{}{"target_type": "video", "target_id": videoID, "reason": "spam"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/moderation/reports", reporter, map[string]interface{}{"target_type": "page", "target_id": videoID, "reason": "spam"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/moderation/reports", reporter, map[string]interface{}{"target_type": "video", "target_id": 0, "reason": "spam"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/moderation/reports", reporter, map[string]interface{}{"target_type": "video", "target_id": videoID, "reason": ""}).status)

	report := h.do("POST", "/api/v1/moderation/reports", reporter, map[string]interface{}{"target_type": "video", "target_id": videoID, "reason": "spam"})
	require.Equal(t, 200, report.status, report.raw)
	reportID := uint(report.body["id"].(float64))
	// 同一个人对同一个对象重复举报：409
	assert.Equal(t, 409, h.do("POST", "/api/v1/moderation/reports", reporter, map[string]interface{}{"target_type": "video", "target_id": videoID, "reason": "spam"}).status)

	// 普通用户进不了管理接口；管理员可以列表、处置
	assert.Equal(t, 403, h.do("GET", "/api/v1/moderation/admin/reports", reporter, nil).status)
	assert.Equal(t, 401, h.do("GET", "/api/v1/moderation/admin/reports", "", nil).status)
	reports := h.do("GET", "/api/v1/moderation/admin/reports?page=1&limit=10", admin, nil)
	require.Equal(t, 200, reports.status, reports.raw)
	assert.GreaterOrEqual(t, reports.body["total"], float64(1))

	assert.Equal(t, 400, h.do("PUT", fmt.Sprintf("/api/v1/moderation/admin/reports/%d/review", reportID), admin, map[string]interface{}{"action": "maybe"}).status)
	assert.Equal(t, 404, h.do("PUT", "/api/v1/moderation/admin/reports/9999/review", admin, map[string]interface{}{"action": "resolved"}).status)
	reviewed := h.do("PUT", fmt.Sprintf("/api/v1/moderation/admin/reports/%d/review", reportID), admin, map[string]interface{}{"action": "resolved", "result": "已下架"})
	require.Equal(t, 200, reviewed.status, reviewed.raw)

	assert.Equal(t, 200, h.do("GET", "/api/v1/moderation/admin/records", admin, nil).status)
	assert.Equal(t, 200, h.do("GET", "/api/v1/moderation/admin/stats", admin, nil).status)
}

// multipart 上传小游戏：用一个最小合法的 zip 包（一个 index.html）。
func gamePackage(t *testing.T) (string, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	require.NoError(t, writer.WriteField("title", "test game"))
	file, err := writer.CreateFormFile("game", "game.zip")
	require.NoError(t, err)
	_, err = file.Write(minimalZip("index.html", "<html><body>hi</body></html>"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return writer.FormDataContentType(), &buf
}

func uploadGame(h *harness, token string) response {
	contentType, body := gamePackage(h.t)
	req, err := http.NewRequest("POST", h.server.URL+"/api/v1/game/upload", body)
	require.NoError(h.t, err)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := h.server.Client().Do(req)
	require.NoError(h.t, err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := response{status: res.StatusCode, raw: string(raw)}
	_ = json.Unmarshal(raw, &out.json)
	if m, ok := out.json.(map[string]interface{}); ok {
		out.body = m
	}
	return out
}

// minimalZip 用标准库生成一个只含单个文件的 zip，作为合法的小游戏包。
func minimalZip(name, content string) []byte {
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	w, _ := zw.Create(name)
	_, _ = w.Write([]byte(content))
	_ = zw.Close()
	return out.Bytes()
}

var _ = require.NoError // require 在包级函数里通过 t 使用；这里保留引用避免误删导入
