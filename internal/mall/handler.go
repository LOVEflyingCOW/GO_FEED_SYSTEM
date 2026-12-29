package mall

import (
	"net/http"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// ---------- 商品 ----------

func (h *Handler) CreateProduct(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req CreateProductRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	product, err := h.service.CreateProduct(c.Request.Context(), accountID, req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

func (h *Handler) UpdateProduct(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	productID, ok := middleware.IDParam(c, "product_id")
	if !ok {
		return
	}

	var req UpdateProductRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	product, err := h.service.UpdateProduct(c.Request.Context(), accountID, productID, req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

func (h *Handler) GetProduct(c *gin.Context) {
	productID, ok := middleware.IDParam(c, "product_id")
	if !ok {
		return
	}

	product, err := h.service.GetProduct(c.Request.Context(), productID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, product)
}

func (h *Handler) ListOnSale(c *gin.Context) {
	page, limit := middleware.PageParams(c, 20, 100)
	keyword := c.Query("keyword")

	resp, err := h.service.ListOnSale(c.Request.Context(), page, limit, keyword)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) ListMyProducts(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)
	resp, err := h.service.ListMyProducts(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// ---------- 订单 ----------

func (h *Handler) CreateOrder(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req CreateOrderRequest
	if !middleware.BindJSON(c, &req) {
		return
	}

	order, err := h.service.CreateOrder(c.Request.Context(), accountID, req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, order)
}

func (h *Handler) PayOrder(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	orderID, ok := middleware.IDParam(c, "order_id")
	if !ok {
		return
	}

	order, err := h.service.PayOrder(c.Request.Context(), accountID, orderID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, order)
}

func (h *Handler) CancelOrder(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	orderID, ok := middleware.IDParam(c, "order_id")
	if !ok {
		return
	}

	order, err := h.service.CancelOrder(c.Request.Context(), accountID, orderID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, order)
}

func (h *Handler) GetOrder(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	orderID, ok := middleware.IDParam(c, "order_id")
	if !ok {
		return
	}

	order, err := h.service.GetOrder(c.Request.Context(), accountID, orderID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, order)
}

func (h *Handler) ListBuyerOrders(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)
	orders, total, err := h.service.ListBuyerOrders(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"orders": orders, "total": total})
}

func (h *Handler) ListSellerOrders(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)
	orders, total, err := h.service.ListSellerOrders(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"orders": orders, "total": total})
}

// TimeoutClose 手动触发一次超时关单（用于运维/测试）
func (h *Handler) TimeoutClose(c *gin.Context) {
	before := time.Now().Add(-orderTimeout)
	closed, err := h.service.CloseTimeoutOrders(c.Request.Context(), before, orderCloseBatch)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"closed": closed})
}

// ---------- 工具 ----------
