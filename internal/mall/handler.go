package mall

import (
	"net/http"
	"strconv"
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
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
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

	productID, err := parseID(c, "product_id")
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req UpdateProductRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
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
	productID, err := parseID(c, "product_id")
	if err != nil {
		apierror.AbortWithError(c, err)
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
	page, limit := parsePage(c)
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

	page, limit := parsePage(c)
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
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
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

	orderID, err := parseID(c, "order_id")
	if err != nil {
		apierror.AbortWithError(c, err)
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

	orderID, err := parseID(c, "order_id")
	if err != nil {
		apierror.AbortWithError(c, err)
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

	orderID, err := parseID(c, "order_id")
	if err != nil {
		apierror.AbortWithError(c, err)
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

	page, limit := parsePage(c)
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

	page, limit := parsePage(c)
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

func parseID(c *gin.Context, name string) (uint, error) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, apierror.ErrInvalidID
	}
	return uint(v), nil
}

func parsePage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	return page, limit
}
