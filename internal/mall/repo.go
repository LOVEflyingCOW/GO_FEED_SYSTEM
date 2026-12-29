package mall

import (
	"context"
	"errors"
	"strings"

	"feedsystem_video_go/internal/pkg/dbutil"

	"gorm.io/gorm"
)

var (
	ErrInsufficientStock = errors.New("insufficient stock")
	ErrInvalidTransition = errors.New("invalid order state transition")
)

// Repository 商城数据访问层，事务内的「条件更新」是防超卖的最终保障
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// DB 暴露底层连接（仅用于批量/调试，业务逻辑应走封装方法）
func (r *Repository) DB() *gorm.DB {
	return r.db
}

// isDuplicateKeyError 判断是否为唯一约束冲突（幂等键 / 订单号重复）
func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint")
}

// ---------- 商品 ----------

func (r *Repository) CreateProduct(ctx context.Context, p *Product) error {
	return r.db.WithContext(ctx).Create(p).Error
}

func (r *Repository) FindProductByID(ctx context.Context, id uint) (*Product, error) {
	var p Product
	if err := r.db.WithContext(ctx).First(&p, id).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// UpdateProductBySeller 仅允许卖家更新自己的商品，返回是否命中记录（防 IDOR）
func (r *Repository) UpdateProductBySeller(ctx context.Context, productID, sellerID uint, updates map[string]interface{}) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Product{}).
		Where("id = ? AND seller_id = ?", productID, sellerID).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// FindProductsBySeller 卖家分页查询自己的商品
func (r *Repository) FindProductsBySeller(ctx context.Context, sellerID uint, page, limit int) ([]Product, int64, error) {
	var list []Product
	var total int64

	q := r.db.WithContext(ctx).Model(&Product{}).Where("seller_id = ?", sellerID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// ListOnSaleProducts 在售商品分页查询，支持标题关键字过滤
func (r *Repository) ListOnSaleProducts(ctx context.Context, page, limit int, keyword string) ([]Product, int64, error) {
	var list []Product
	var total int64

	q := r.db.WithContext(ctx).Model(&Product{}).Where("status = ?", ProductStatusOnSale)
	if keyword != "" {
		q = q.Where(dbutil.LikeExpr("title"), dbutil.ContainsPattern(keyword))
	}

	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// DeductStockTx 在事务内做条件扣减（stock >= quantity），原子防超卖
func deductStockTx(ctx context.Context, tx *gorm.DB, productID uint, quantity int64) error {
	res := tx.WithContext(ctx).Model(&Product{}).
		Where("id = ? AND status = ? AND stock >= ?", productID, ProductStatusOnSale, quantity).
		Updates(map[string]interface{}{
			"stock":   gorm.Expr("stock - ?", quantity),
			"version": gorm.Expr("version + 1"),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrInsufficientStock
	}
	return nil
}

// restoreStockTx 在事务内回补库存
func restoreStockTx(ctx context.Context, tx *gorm.DB, item OrderItem) error {
	return tx.WithContext(ctx).Model(&Product{}).
		Where("id = ?", item.ProductID).
		Updates(map[string]interface{}{
			"stock":   gorm.Expr("stock + ?", item.Quantity),
			"version": gorm.Expr("version + 1"),
		}).Error
}

// ---------- 订单 ----------

// CreateOrderWithStock 事务：扣库存 + 建订单 + 建明细，任一失败整体回滚
func (r *Repository) CreateOrderWithStock(ctx context.Context, order *Order, item *OrderItem, productID uint, quantity int64) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := deductStockTx(ctx, tx, productID, quantity); err != nil {
			return err
		}
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		item.OrderID = order.ID
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		return nil
	})
}

// FindOrderByIdempotencyKey 幂等查询（返回 gorm.ErrRecordNotFound 表示未处理过）
func (r *Repository) FindOrderByIdempotencyKey(ctx context.Context, buyerID uint, key string) (*Order, error) {
	var o Order
	if err := r.db.WithContext(ctx).
		Where("buyer_id = ? AND idempotency_key = ?", buyerID, key).
		First(&o).Error; err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *Repository) FindOrderByOrderNo(ctx context.Context, orderNo string) (*Order, error) {
	var o Order
	if err := r.db.WithContext(ctx).Where("order_no = ?", orderNo).First(&o).Error; err != nil {
		return nil, err
	}
	return &o, nil
}

func (r *Repository) FindOrderByID(ctx context.Context, id uint) (*Order, error) {
	var o Order
	if err := r.db.WithContext(ctx).First(&o, id).Error; err != nil {
		return nil, err
	}
	return &o, nil
}

// FindOrderItemsByOrderIDs 批量查询订单明细（避免 N+1）
func (r *Repository) FindOrderItemsByOrderIDs(ctx context.Context, orderIDs []uint) ([]OrderItem, error) {
	if len(orderIDs) == 0 {
		return []OrderItem{}, nil
	}
	var items []OrderItem
	if err := r.db.WithContext(ctx).Where("order_id IN ?", orderIDs).Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

// ListOrdersByBuyer 买家订单分页
func (r *Repository) ListOrdersByBuyer(ctx context.Context, buyerID uint, page, limit int) ([]Order, int64, error) {
	var list []Order
	var total int64

	q := r.db.WithContext(ctx).Model(&Order{}).Where("buyer_id = ?", buyerID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// ListOrdersBySeller 卖家订单分页
func (r *Repository) ListOrdersBySeller(ctx context.Context, sellerID uint, page, limit int) ([]Order, int64, error) {
	var list []Order
	var total int64

	q := r.db.WithContext(ctx).Model(&Order{}).Where("seller_id = ?", sellerID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	if err := q.Order("created_at DESC").Offset(offset).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// UpdateOrderStatus 状态机流转（条件：当前状态必须为 from，防并发重复流转）
func (r *Repository) UpdateOrderStatus(ctx context.Context, orderID uint, from, to string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&Order{}).
		Where("id = ? AND status = ?", orderID, from).
		Update("status", to)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, ErrInvalidTransition
	}
	return true, nil
}

// TransitionOrderAndRestoreStock 事务：状态流转 + 回补库存（取消/超时关闭）
func (r *Repository) TransitionOrderAndRestoreStock(ctx context.Context, orderID uint, from, to string, items []OrderItem) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Order{}).Where("id = ? AND status = ?", orderID, from).Update("status", to)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInvalidTransition
		}
		for _, it := range items {
			if err := restoreStockTx(ctx, tx, it); err != nil {
				return err
			}
		}
		return nil
	})
}

// FindPendingOrdersOlderThan 查找超时未支付的待支付订单（用于超时关单补偿）
func (r *Repository) FindPendingOrdersOlderThan(ctx context.Context, before interface{}, limit int) ([]Order, error) {
	var list []Order
	if err := r.db.WithContext(ctx).
		Where("status = ? AND created_at < ?", OrderStatusPending, before).
		Order("created_at ASC").
		Limit(limit).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}
