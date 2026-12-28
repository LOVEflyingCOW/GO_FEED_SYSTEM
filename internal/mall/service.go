package mall

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"

	"gorm.io/gorm"
)

const (
	orderLockTTL     = 3 * time.Second
	orderLockRetries = 2
	orderTimeout     = 15 * time.Minute
	orderCloseBatch  = 200
	defaultPageSize  = 20
	maxPageSize      = 100
)

// Service 商城业务层：编排商品/订单生命周期，保证高并发下的数据一致性
type Service struct {
	repo  *Repository
	cache *redis.Client
}

func NewService(repo *Repository, cache *redis.Client) *Service {
	return &Service{repo: repo, cache: cache}
}

// genOrderNo 生成订单号：时间戳 + 随机串，配合唯一索引保证不重复
func genOrderNo() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("M%s%08x", time.Now().Format("20060102150405.000000000"), b)
}

// normalizePage 归一化分页参数
func normalizePage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > maxPageSize {
		limit = defaultPageSize
	}
	return page, limit
}

// toOrderResponse 组装订单响应并批量填充明细
func (s *Service) toOrderResponse(ctx context.Context, order *Order) (*OrderResponse, error) {
	items, err := s.repo.FindOrderItemsByOrderIDs(ctx, []uint{order.ID})
	if err != nil {
		return nil, err
	}
	return &OrderResponse{
		ID:          order.ID,
		OrderNo:     order.OrderNo,
		BuyerID:     order.BuyerID,
		SellerID:    order.SellerID,
		Status:      order.Status,
		TotalAmount: order.TotalAmount,
		Items:       items,
		CreatedAt:   order.CreatedAt,
		UpdatedAt:   order.UpdatedAt,
	}, nil
}

func (s *Service) fillOrderItems(ctx context.Context, orders []Order) ([]OrderResponse, error) {
	orderIDs := make([]uint, 0, len(orders))
	for _, o := range orders {
		orderIDs = append(orderIDs, o.ID)
	}

	items, err := s.repo.FindOrderItemsByOrderIDs(ctx, orderIDs)
	if err != nil {
		return nil, err
	}

	itemMap := make(map[uint][]OrderItem, len(orders))
	for _, it := range items {
		itemMap[it.OrderID] = append(itemMap[it.OrderID], it)
	}

	resp := make([]OrderResponse, 0, len(orders))
	for _, o := range orders {
		its := itemMap[o.ID]
		if its == nil {
			its = []OrderItem{}
		}
		resp = append(resp, OrderResponse{
			ID:          o.ID,
			OrderNo:     o.OrderNo,
			BuyerID:     o.BuyerID,
			SellerID:    o.SellerID,
			Status:      o.Status,
			TotalAmount: o.TotalAmount,
			Items:       its,
			CreatedAt:   o.CreatedAt,
			UpdatedAt:   o.UpdatedAt,
		})
	}
	return resp, nil
}

// ---------- 商品 ----------

// CreateProduct 上架商品
func (s *Service) CreateProduct(ctx context.Context, sellerID uint, req CreateProductRequest) (*Product, error) {
	if req.Title == "" {
		return nil, apierror.ErrValidation
	}
	if req.Price < 0 || req.Stock < 0 {
		return nil, apierror.ErrValidation
	}

	product := &Product{
		SellerID:    sellerID,
		Title:       req.Title,
		Description: req.Description,
		Price:       req.Price,
		Stock:       req.Stock,
		Status:      ProductStatusOnSale,
		Version:     0,
	}

	if err := s.repo.CreateProduct(ctx, product); err != nil {
		return nil, err
	}
	return product, nil
}

// UpdateProduct 编辑商品（仅卖家本人可操作，防 IDOR）
func (s *Service) UpdateProduct(ctx context.Context, sellerID, productID uint, req UpdateProductRequest) (*Product, error) {
	updates := map[string]interface{}{}
	if req.Title != nil {
		if *req.Title == "" {
			return nil, apierror.ErrValidation
		}
		updates["title"] = *req.Title
	}
	if req.Description != nil {
		updates["description"] = *req.Description
	}
	if req.Price != nil {
		if *req.Price < 0 {
			return nil, apierror.ErrValidation
		}
		updates["price"] = *req.Price
	}
	if req.Stock != nil {
		if *req.Stock < 0 {
			return nil, apierror.ErrValidation
		}
		updates["stock"] = *req.Stock
	}
	if req.Status != nil {
		if *req.Status != ProductStatusOnSale && *req.Status != ProductStatusOffSale {
			return nil, apierror.ErrValidation
		}
		updates["status"] = *req.Status
	}

	if len(updates) == 0 {
		return nil, apierror.ErrValidation
	}

	ok, err := s.repo.UpdateProductBySeller(ctx, productID, sellerID, updates)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apierror.ErrProductNotFound
	}

	return s.repo.FindProductByID(ctx, productID)
}

// GetProduct 查询商品详情
func (s *Service) GetProduct(ctx context.Context, id uint) (*Product, error) {
	product, err := s.repo.FindProductByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrProductNotFound
		}
		return nil, err
	}
	return product, nil
}

// ListMyProducts 卖家查看自己上架的商品
func (s *Service) ListMyProducts(ctx context.Context, sellerID uint, page, limit int) (*ProductListResponse, error) {
	page, limit = normalizePage(page, limit)
	products, total, err := s.repo.FindProductsBySeller(ctx, sellerID, page, limit)
	if err != nil {
		return nil, err
	}
	return &ProductListResponse{Products: products, Total: total}, nil
}

// ListOnSale 查看在售商品列表（支持关键字过滤）
func (s *Service) ListOnSale(ctx context.Context, page, limit int, keyword string) (*ProductListResponse, error) {
	page, limit = normalizePage(page, limit)
	products, total, err := s.repo.ListOnSaleProducts(ctx, page, limit, keyword)
	if err != nil {
		return nil, err
	}
	return &ProductListResponse{Products: products, Total: total}, nil
}

// ---------- 订单 ----------

// acquireOrderLock 获取下单幂等锁：同一用户 + 同一幂等键串行化，避免并发重复建单
func (s *Service) acquireOrderLock(ctx context.Context, buyerID uint, key string) (func(), error) {
	if s.cache == nil {
		return nil, nil
	}
	lockKey := s.cache.Key("mall:order:%d:%s", buyerID, key)
	token := fmt.Sprintf("%d-%s-%d", buyerID, key, time.Now().UnixNano())
	ok, err := s.cache.Lock(ctx, lockKey, token, orderLockTTL, orderLockRetries)
	if err != nil {
		logger.Warn("Mall", "failed to acquire order lock: %v", err)
		return nil, err
	}
	if !ok {
		return nil, apierror.ErrSystemBusy
	}
	return func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := s.cache.Unlock(unlockCtx, lockKey, token); err != nil {
			logger.Warn("Mall", "failed to release order lock: %v", err)
		}
	}, nil
}

// CreateOrder 下单：幂等键防重复 + 条件扣减库存防超卖
func (s *Service) CreateOrder(ctx context.Context, buyerID uint, req CreateOrderRequest) (*OrderResponse, error) {
	if req.Quantity < 1 {
		return nil, apierror.ErrValidation
	}
	if req.IdempotencyKey == "" {
		return nil, apierror.ErrValidation
	}

	// 幂等：已处理过同一请求则直接返回原订单
	if existing, err := s.repo.FindOrderByIdempotencyKey(ctx, buyerID, req.IdempotencyKey); err == nil {
		return s.toOrderResponse(ctx, existing)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	product, err := s.repo.FindProductByID(ctx, req.ProductID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrProductNotFound
		}
		return nil, err
	}
	if product.Status != ProductStatusOnSale || product.Stock < req.Quantity {
		return nil, apierror.ErrInsufficientStock
	}
	if product.SellerID == buyerID {
		return nil, apierror.ErrCannotBuyOwnProduct
	}

	unlock, err := s.acquireOrderLock(ctx, buyerID, req.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if unlock != nil {
		defer unlock()
	}

	// 加锁后二次幂等检查，避免锁内重复扣库存
	if existing, err := s.repo.FindOrderByIdempotencyKey(ctx, buyerID, req.IdempotencyKey); err == nil {
		return s.toOrderResponse(ctx, existing)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	order := &Order{
		OrderNo:        genOrderNo(),
		IdempotencyKey: req.IdempotencyKey,
		BuyerID:        buyerID,
		SellerID:       product.SellerID,
		Status:         OrderStatusPending,
		TotalAmount:    product.Price * req.Quantity,
	}
	item := &OrderItem{
		ProductID: product.ID,
		Title:     product.Title,
		Price:     product.Price,
		Quantity:  req.Quantity,
	}

	if err := s.repo.CreateOrderWithStock(ctx, order, item, product.ID, req.Quantity); err != nil {
		if isDuplicateKeyError(err) {
			if existing, e := s.repo.FindOrderByIdempotencyKey(ctx, buyerID, req.IdempotencyKey); e == nil {
				return s.toOrderResponse(ctx, existing)
			}
		}
		if errors.Is(err, ErrInsufficientStock) {
			return nil, apierror.ErrInsufficientStock
		}
		return nil, err
	}

	return s.toOrderResponse(ctx, order)
}

// PayOrder 支付：待支付 -> 已支付
func (s *Service) PayOrder(ctx context.Context, buyerID, orderID uint) (*OrderResponse, error) {
	order, err := s.repo.FindOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrOrderNotFound
		}
		return nil, err
	}
	if order.BuyerID != buyerID {
		return nil, apierror.ErrOrderAccessDenied
	}

	if _, err := s.repo.UpdateOrderStatus(ctx, orderID, OrderStatusPending, OrderStatusPaid); err != nil {
		if errors.Is(err, ErrInvalidTransition) {
			return nil, apierror.ErrInvalidOrderTransition
		}
		return nil, err
	}

	updated, err := s.repo.FindOrderByID(ctx, orderID)
	if err != nil {
		return nil, err
	}
	return s.toOrderResponse(ctx, updated)
}

// CancelOrder 取消：待支付 -> 已取消，并回补库存
func (s *Service) CancelOrder(ctx context.Context, buyerID, orderID uint) (*OrderResponse, error) {
	order, err := s.repo.FindOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrOrderNotFound
		}
		return nil, err
	}
	if order.BuyerID != buyerID {
		return nil, apierror.ErrOrderAccessDenied
	}

	items, err := s.repo.FindOrderItemsByOrderIDs(ctx, []uint{orderID})
	if err != nil {
		return nil, err
	}

	if err := s.repo.TransitionOrderAndRestoreStock(ctx, orderID, OrderStatusPending, OrderStatusCancelled, items); err != nil {
		if errors.Is(err, ErrInvalidTransition) {
			return nil, apierror.ErrInvalidOrderTransition
		}
		return nil, err
	}

	updated, err := s.repo.FindOrderByID(ctx, orderID)
	if err != nil {
		return nil, err
	}
	return s.toOrderResponse(ctx, updated)
}

// CloseTimeoutOrders 超时关单补偿：关闭超过超时时间的待支付订单并回补库存
func (s *Service) CloseTimeoutOrders(ctx context.Context, before time.Time, limit int) (int, error) {
	if limit < 1 {
		limit = orderCloseBatch
	}
	orders, err := s.repo.FindPendingOrdersOlderThan(ctx, before, limit)
	if err != nil {
		return 0, err
	}

	closed := 0
	for _, o := range orders {
		items, err := s.repo.FindOrderItemsByOrderIDs(ctx, []uint{o.ID})
		if err != nil {
			logger.Warn("Mall", "load items for timeout order %d failed: %v", o.ID, err)
			continue
		}
		if err := s.repo.TransitionOrderAndRestoreStock(ctx, o.ID, OrderStatusPending, OrderStatusClosed, items); err != nil {
			if errors.Is(err, ErrInvalidTransition) {
				continue
			}
			logger.Warn("Mall", "close timeout order %d failed: %v", o.ID, err)
			continue
		}
		closed++
	}
	return closed, nil
}

// ListBuyerOrders 买家查看自己的订单
func (s *Service) ListBuyerOrders(ctx context.Context, buyerID uint, page, limit int) ([]OrderResponse, int64, error) {
	page, limit = normalizePage(page, limit)
	orders, total, err := s.repo.ListOrdersByBuyer(ctx, buyerID, page, limit)
	if err != nil {
		return nil, 0, err
	}
	resp, err := s.fillOrderItems(ctx, orders)
	if err != nil {
		return nil, 0, err
	}
	return resp, total, nil
}

// ListSellerOrders 卖家查看自己收到的订单
func (s *Service) ListSellerOrders(ctx context.Context, sellerID uint, page, limit int) ([]OrderResponse, int64, error) {
	page, limit = normalizePage(page, limit)
	orders, total, err := s.repo.ListOrdersBySeller(ctx, sellerID, page, limit)
	if err != nil {
		return nil, 0, err
	}
	resp, err := s.fillOrderItems(ctx, orders)
	if err != nil {
		return nil, 0, err
	}
	return resp, total, nil
}

// GetOrder 查看订单详情（仅买家或卖家本人可见）
func (s *Service) GetOrder(ctx context.Context, accountID, orderID uint) (*OrderResponse, error) {
	order, err := s.repo.FindOrderByID(ctx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apierror.ErrOrderNotFound
		}
		return nil, err
	}
	if order.BuyerID != accountID && order.SellerID != accountID {
		return nil, apierror.ErrOrderAccessDenied
	}
	return s.toOrderResponse(ctx, order)
}
