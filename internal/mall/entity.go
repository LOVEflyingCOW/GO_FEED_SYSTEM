package mall

import "time"

// 商品状态
const (
	ProductStatusOnSale  = "on_sale"
	ProductStatusOffSale = "off_sale"
)

// 订单状态机：待支付 -> 已支付 / 已取消 / 超时关闭
const (
	OrderStatusPending   = "pending_payment"
	OrderStatusPaid      = "paid"
	OrderStatusCancelled = "cancelled"
	OrderStatusClosed    = "timeout_closed"
)

// Product 商品（百万级并发下以「条件更新 + 版本号乐观锁」防超卖）
type Product struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	SellerID    uint      `gorm:"index:idx_product_seller" json:"seller_id"`
	Title       string    `gorm:"type:varchar(255)" json:"title"`
	Description string    `gorm:"type:text" json:"description,omitempty"`
	Price       int64     `gorm:"index:idx_product_price" json:"price"`
	Stock       int64     `json:"stock"`
	Status      string    `gorm:"type:varchar(32);index:idx_product_status;default:on_sale" json:"status"`
	Version     int64     `gorm:"default:0" json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Order 订单（OrderNo 与 IdempotencyKey 双唯一约束防重复下单）
type Order struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	OrderNo        string    `gorm:"type:varchar(64);uniqueIndex:idx_order_no" json:"order_no"`
	IdempotencyKey string    `gorm:"type:varchar(64);uniqueIndex:idx_order_idem" json:"-"`
	BuyerID        uint      `gorm:"index:idx_order_buyer" json:"buyer_id"`
	SellerID       uint      `gorm:"index:idx_order_seller" json:"seller_id"`
	Status         string    `gorm:"type:varchar(32);index:idx_order_status;default:pending_payment" json:"status"`
	TotalAmount    int64     `json:"total_amount"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// OrderItem 订单明细
type OrderItem struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	OrderID   uint      `gorm:"index:idx_order_item_order" json:"order_id"`
	ProductID uint      `gorm:"index:idx_order_item_product" json:"product_id"`
	Title     string    `gorm:"type:varchar(255)" json:"title"`
	Price     int64     `json:"price"`
	Quantity  int64     `json:"quantity"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateProductRequest 上架商品请求
type CreateProductRequest struct {
	Title       string `json:"title" binding:"required,max=200"`
	Description string `json:"description" binding:"max=2000"`
	Price       int64  `json:"price" binding:"gte=0"`
	Stock       int64  `json:"stock" binding:"gte=0"`
}

// UpdateProductRequest 编辑商品请求
type UpdateProductRequest struct {
	Title       *string `json:"title" binding:"omitempty,min=1,max=200"`
	Description *string `json:"description" binding:"omitempty,max=2000"`
	Price       *int64  `json:"price" binding:"omitempty,gte=0"`
	Stock       *int64  `json:"stock" binding:"omitempty,gte=0"`
	Status      *string `json:"status" binding:"omitempty,oneof=on_sale off_sale"`
}

// CreateOrderRequest 下单请求（幂等键防重复提交）
type CreateOrderRequest struct {
	ProductID      uint   `json:"product_id" binding:"required"`
	Quantity       int64  `json:"quantity" binding:"required,gt=0"`
	IdempotencyKey string `json:"idempotency_key" binding:"required,max=64"`
}

// OrderResponse 订单返回
type OrderResponse struct {
	ID          uint        `json:"id"`
	OrderNo     string      `json:"order_no"`
	BuyerID     uint        `json:"buyer_id"`
	SellerID    uint        `json:"seller_id"`
	Status      string      `json:"status"`
	TotalAmount int64       `json:"total_amount"`
	Items       []OrderItem `json:"items"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// ProductListResponse 商品列表返回
type ProductListResponse struct {
	Products []Product `json:"products"`
	Total    int64     `json:"total"`
}
