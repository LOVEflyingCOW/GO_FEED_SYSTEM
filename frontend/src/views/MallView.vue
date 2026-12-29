<script setup lang="ts">
import { ref, onMounted } from 'vue';
import { errorMessage } from '@/composables/useToast';
import { useRouter } from 'vue-router';
import { useUserStore } from '@/stores/user';
import { mallAPI } from '@/api';
import type { Product, Order } from '@/types';
import { ArrowLeft, Store, Package, ShoppingBag, Plus, Search, RefreshCw } from '@lucide/vue';

const router = useRouter();
const userStore = useUserStore();

type Tab = 'market' | 'mine' | 'orders';
const activeTab = ref<Tab>('market');

const loading = ref(false);
const toast = ref('');
let toastTimer: ReturnType<typeof setTimeout> | null = null;

const showToast = (msg: string) => {
  toast.value = msg;
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.value = '';
  }, 2500);
};

const formatPrice = (v: number) => '¥' + v.toLocaleString('zh-CN');

const formatTime = (timeStr: string) => {
  if (!timeStr) return '';
  const d = new Date(timeStr);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
};

const orderStatusText: Record<string, string> = {
  pending_payment: '待支付',
  paid: '已支付',
  cancelled: '已取消',
  timeout_closed: '已超时关闭',
};

const orderStatusClass: Record<string, string> = {
  pending_payment: 'status-pending',
  paid: 'status-paid',
  cancelled: 'status-cancelled',
  timeout_closed: 'status-closed',
};

// ---------- 商品市场 ----------
const products = ref<Product[]>([]);
const keyword = ref('');

const loadProducts = async () => {
  loading.value = true;
  try {
    const res = await mallAPI.listProducts(1, 100, keyword.value.trim() || undefined);
    products.value = res.products || [];
  } catch (err) {
    showToast(errorMessage(err, '加载商品失败'));
  } finally {
    loading.value = false;
  }
};

// ---------- 我的商品 ----------
const myProducts = ref<Product[]>([]);
const showProductForm = ref(false);
const editingProduct = ref<Product | null>(null);
const productForm = ref({ title: '', description: '', price: 0, stock: 0 });

const loadMyProducts = async () => {
  loading.value = true;
  try {
    const res = await mallAPI.listMyProducts(1, 100);
    myProducts.value = res.products || [];
  } catch (err) {
    showToast(errorMessage(err, '加载我的商品失败'));
  } finally {
    loading.value = false;
  }
};

const openCreateProduct = () => {
  editingProduct.value = null;
  productForm.value = { title: '', description: '', price: 0, stock: 0 };
  showProductForm.value = true;
};

const openEditProduct = (p: Product) => {
  editingProduct.value = p;
  productForm.value = {
    title: p.title,
    description: p.description || '',
    price: p.price,
    stock: p.stock,
  };
  showProductForm.value = true;
};

const submitProduct = async () => {
  if (!productForm.value.title.trim()) {
    showToast('请输入商品标题');
    return;
  }
  if (productForm.value.price < 0 || productForm.value.stock < 0) {
    showToast('价格和库存不能为负数');
    return;
  }
  try {
    if (editingProduct.value) {
      await mallAPI.updateProduct(editingProduct.value.id, {
        title: productForm.value.title,
        description: productForm.value.description,
        price: productForm.value.price,
        stock: productForm.value.stock,
      });
      showToast('商品已更新');
    } else {
      await mallAPI.createProduct({
        title: productForm.value.title,
        description: productForm.value.description,
        price: productForm.value.price,
        stock: productForm.value.stock,
      });
      showToast('商品已上架');
    }
    showProductForm.value = false;
    await Promise.all([loadMyProducts(), loadProducts()]);
  } catch (err) {
    showToast(errorMessage(err, '保存商品失败'));
  }
};

const toggleProductStatus = async (p: Product) => {
  const next = p.status === 'on_sale' ? 'off_sale' : 'on_sale';
  try {
    await mallAPI.updateProduct(p.id, { status: next });
    showToast(next === 'on_sale' ? '已上架' : '已下架');
    await loadMyProducts();
  } catch (err) {
    showToast(errorMessage(err, '操作失败'));
  }
};

// ---------- 购买 ----------
const showBuy = ref(false);
const buyProduct = ref<Product | null>(null);
const buyQuantity = ref(1);

const openBuy = (p: Product) => {
  buyProduct.value = p;
  buyQuantity.value = 1;
  showBuy.value = true;
};

const genIdempotencyKey = () => {
  if (typeof crypto !== 'undefined' && crypto.randomUUID) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
};

const submitOrder = async () => {
  if (!buyProduct.value) return;
  if (buyQuantity.value < 1 || buyQuantity.value > buyProduct.value.stock) {
    showToast('购买数量不合法');
    return;
  }
  try {
    await mallAPI.createOrder({
      product_id: buyProduct.value.id,
      quantity: buyQuantity.value,
      idempotency_key: genIdempotencyKey(),
    });
    showBuy.value = false;
    showToast('下单成功，请尽快支付');
    await Promise.all([loadProducts(), loadMyOrders()]);
  } catch (err) {
    showToast(errorMessage(err, '下单失败'));
  }
};

// ---------- 订单 ----------
const orderSub = ref<'buyer' | 'seller'>('buyer');
const buyerOrders = ref<Order[]>([]);
const sellerOrders = ref<Order[]>([]);

const loadMyOrders = async () => {
  try {
    const res = await mallAPI.listMyOrders(1, 100);
    buyerOrders.value = res.orders || [];
  } catch (err) {
    showToast(errorMessage(err, '加载我的订单失败'));
  }
};

const loadSalesOrders = async () => {
  try {
    const res = await mallAPI.listSalesOrders(1, 100);
    sellerOrders.value = res.orders || [];
  } catch (err) {
    showToast(errorMessage(err, '加载销售订单失败'));
  }
};

const payOrder = async (o: Order) => {
  try {
    await mallAPI.payOrder(o.id);
    showToast('支付成功');
    await loadMyOrders();
  } catch (err) {
    showToast(errorMessage(err, '支付失败'));
  }
};

const cancelOrder = async (o: Order) => {
  try {
    await mallAPI.cancelOrder(o.id);
    showToast('订单已取消');
    await loadMyOrders();
  } catch (err) {
    showToast(errorMessage(err, '取消失败'));
  }
};

// ---------- 页面初始化 ----------
onMounted(() => {
  if (!userStore.isLoggedIn) {
    router.push('/login');
    return;
  }
  loadProducts();
  loadMyProducts();
  loadMyOrders();
  loadSalesOrders();
});

const switchTab = (tab: Tab) => {
  activeTab.value = tab;
  if (tab === 'market') loadProducts();
  else if (tab === 'mine') loadMyProducts();
  else if (tab === 'orders') {
    loadMyOrders();
    loadSalesOrders();
  }
};
</script>

<template>
  <div class="mall-page">
    <header class="mall-header">
      <button class="icon-btn" @click="router.back()">
        <ArrowLeft :size="22" />
      </button>
      <h1 class="mall-title">商城</h1>
      <button class="icon-btn" @click="switchTab(activeTab)">
        <RefreshCw :size="20" />
      </button>
    </header>

    <nav class="mall-tabs">
      <button
        v-for="tab in [
          { key: 'market', label: '商品市场', icon: Store },
          { key: 'mine', label: '我的商品', icon: Package },
          { key: 'orders', label: '订单', icon: ShoppingBag },
        ] as const"
        :key="tab.key"
        class="mall-tab"
        :class="{ active: activeTab === tab.key }"
        @click="switchTab(tab.key)"
      >
        <component :is="tab.icon" :size="16" />
        <span>{{ tab.label }}</span>
      </button>
    </nav>

    <main class="mall-body">
      <!-- 商品市场 -->
      <section v-if="activeTab === 'market'" class="tab-panel">
        <div class="search-bar">
          <input
            v-model="keyword"
            type="text"
            placeholder="搜索商品..."
            class="search-input"
            @keyup.enter="loadProducts"
          />
          <button class="search-btn" @click="loadProducts">
            <Search :size="16" />
          </button>
        </div>

        <div v-if="loading && products.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="products.length === 0" class="empty-state">
          <p>暂无在售商品</p>
        </div>
        <div v-else class="product-grid">
          <div v-for="p in products" :key="p.id" class="product-card">
            <div class="product-main">
              <div class="product-title">{{ p.title }}</div>
              <p v-if="p.description" class="product-desc">{{ p.description }}</p>
              <div class="product-meta">
                <span class="product-price">{{ formatPrice(p.price) }}</span>
                <span class="product-stock">库存 {{ p.stock }}</span>
              </div>
            </div>
            <button class="buy-btn" :disabled="p.stock <= 0" @click="openBuy(p)">
              {{ p.stock <= 0 ? '已售罄' : '购买' }}
            </button>
          </div>
        </div>
      </section>

      <!-- 我的商品 -->
      <section v-if="activeTab === 'mine'" class="tab-panel">
        <button class="primary-btn create-btn" @click="openCreateProduct">
          <Plus :size="18" />
          <span>上架商品</span>
        </button>

        <div v-if="loading && myProducts.length === 0" class="loading-state">
          <div class="spinner"></div>
          <p>加载中...</p>
        </div>
        <div v-else-if="myProducts.length === 0" class="empty-state">
          <p>暂无商品，点击上方按钮上架</p>
        </div>
        <div v-else class="product-grid">
          <div v-for="p in myProducts" :key="p.id" class="product-card">
            <div class="product-main">
              <div class="product-title">{{ p.title }}</div>
              <p v-if="p.description" class="product-desc">{{ p.description }}</p>
              <div class="product-meta">
                <span class="product-price">{{ formatPrice(p.price) }}</span>
                <span class="product-stock">库存 {{ p.stock }}</span>
                <span class="product-status" :class="{ off: p.status !== 'on_sale' }">
                  {{ p.status === 'on_sale' ? '在售' : '已下架' }}
                </span>
              </div>
            </div>
            <div class="product-actions">
              <button class="mini-btn" @click="openEditProduct(p)">编辑</button>
              <button class="mini-btn" @click="toggleProductStatus(p)">
                {{ p.status === 'on_sale' ? '下架' : '上架' }}
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 订单 -->
      <section v-if="activeTab === 'orders'" class="tab-panel">
        <div class="order-subtabs">
          <button
            class="order-subtab"
            :class="{ active: orderSub === 'buyer' }"
            @click="orderSub = 'buyer'"
          >
            我购买的
          </button>
          <button
            class="order-subtab"
            :class="{ active: orderSub === 'seller' }"
            @click="orderSub = 'seller'"
          >
            我卖出的
          </button>
        </div>

        <template v-if="orderSub === 'buyer'">
          <div v-if="buyerOrders.length === 0" class="empty-state">
            <p>暂无购买订单</p>
          </div>
          <div v-else class="order-list">
            <div v-for="o in buyerOrders" :key="o.id" class="order-card">
              <div class="order-head">
                <span class="order-no">{{ o.order_no }}</span>
                <span class="order-status" :class="orderStatusClass[o.status]">
                  {{ orderStatusText[o.status] || o.status }}
                </span>
              </div>
              <div v-for="it in o.items" :key="it.id" class="order-item">
                <span class="order-item-title">{{ it.title }}</span>
                <span class="order-item-qty">x{{ it.quantity }}</span>
                <span class="order-item-price">{{ formatPrice(it.price) }}</span>
              </div>
              <div class="order-foot">
                <span class="order-total">合计 {{ formatPrice(o.total_amount) }}</span>
                <span class="order-time">{{ formatTime(o.created_at) }}</span>
              </div>
              <div v-if="o.status === 'pending_payment'" class="order-actions">
                <button class="mini-btn danger" @click="cancelOrder(o)">取消</button>
                <button class="mini-btn primary" @click="payOrder(o)">支付</button>
              </div>
            </div>
          </div>
        </template>

        <template v-else>
          <div v-if="sellerOrders.length === 0" class="empty-state">
            <p>暂无销售订单</p>
          </div>
          <div v-else class="order-list">
            <div v-for="o in sellerOrders" :key="o.id" class="order-card">
              <div class="order-head">
                <span class="order-no">{{ o.order_no }}</span>
                <span class="order-status" :class="orderStatusClass[o.status]">
                  {{ orderStatusText[o.status] || o.status }}
                </span>
              </div>
              <div v-for="it in o.items" :key="it.id" class="order-item">
                <span class="order-item-title">{{ it.title }}</span>
                <span class="order-item-qty">x{{ it.quantity }}</span>
                <span class="order-item-price">{{ formatPrice(it.price) }}</span>
              </div>
              <div class="order-foot">
                <span class="order-total">合计 {{ formatPrice(o.total_amount) }}</span>
                <span class="order-time">{{ formatTime(o.created_at) }}</span>
              </div>
            </div>
          </div>
        </template>
      </section>
    </main>

    <!-- 商品表单弹窗 -->
    <div v-if="showProductForm" class="modal" @click.self="showProductForm = false">
      <div class="modal-card">
        <h3>{{ editingProduct ? '编辑商品' : '上架商品' }}</h3>
        <input v-model="productForm.title" type="text" placeholder="商品标题" class="form-input" />
        <textarea
          v-model="productForm.description"
          placeholder="商品描述（可选）"
          class="form-textarea"
          rows="3"
        ></textarea>
        <div class="form-row">
          <input
            v-model.number="productForm.price"
            type="number"
            min="0"
            placeholder="价格"
            class="form-input"
          />
          <input
            v-model.number="productForm.stock"
            type="number"
            min="0"
            placeholder="库存"
            class="form-input"
          />
        </div>
        <div class="modal-actions">
          <button class="mini-btn" @click="showProductForm = false">取消</button>
          <button class="mini-btn primary" @click="submitProduct">保存</button>
        </div>
      </div>
    </div>

    <!-- 购买弹窗 -->
    <div v-if="showBuy && buyProduct" class="modal" @click.self="showBuy = false">
      <div class="modal-card">
        <h3>购买商品</h3>
        <div class="buy-info">
          <p class="buy-title">{{ buyProduct.title }}</p>
          <p class="buy-price">{{ formatPrice(buyProduct.price) }}</p>
          <p class="buy-stock">剩余库存 {{ buyProduct.stock }}</p>
        </div>
        <div class="form-row">
          <label class="form-label">数量</label>
          <input
            v-model.number="buyQuantity"
            type="number"
            min="1"
            :max="buyProduct.stock"
            class="form-input"
          />
        </div>
        <div class="modal-actions">
          <button class="mini-btn" @click="showBuy = false">取消</button>
          <button class="mini-btn primary" @click="submitOrder">确认下单</button>
        </div>
      </div>
    </div>

    <div v-if="toast" class="toast">{{ toast }}</div>
  </div>
</template>

<style scoped>
.mall-page {
  min-height: 100vh;
  background: #0f0f12;
  color: #eee;
  display: flex;
  flex-direction: column;
}

.mall-header {
  position: sticky;
  top: 0;
  z-index: 10;
  height: 56px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 16px;
  background: rgba(15, 15, 18, 0.95);
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.mall-title {
  font-size: 18px;
  font-weight: 600;
  margin: 0;
}

.icon-btn {
  background: none;
  border: none;
  color: #eee;
  cursor: pointer;
  padding: 8px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  transition: background 0.2s;
}

.icon-btn:hover {
  background: rgba(255, 255, 255, 0.08);
}

.mall-tabs {
  display: flex;
  gap: 8px;
  padding: 12px 16px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
  background: rgba(15, 15, 18, 0.9);
  position: sticky;
  top: 56px;
  z-index: 9;
}

.mall-tab {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  padding: 10px 12px;
  border: none;
  border-radius: 12px;
  background: rgba(255, 255, 255, 0.04);
  color: #bbb;
  cursor: pointer;
  font-size: 14px;
  transition: all 0.2s;
}

.mall-tab.active {
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  color: #fff;
}

.mall-body {
  flex: 1;
  padding: 16px;
  padding-bottom: 80px;
}

.tab-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.search-bar {
  display: flex;
  gap: 8px;
}

.search-input {
  flex: 1;
  height: 40px;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 12px;
  padding: 0 14px;
  color: #eee;
  font-size: 14px;
}

.search-btn {
  width: 40px;
  height: 40px;
  background: #ff2d55;
  border: none;
  border-radius: 12px;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.product-grid {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.product-card {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 14px;
  display: flex;
  gap: 12px;
  align-items: center;
}

.product-main {
  flex: 1;
  min-width: 0;
}

.product-title {
  font-size: 16px;
  font-weight: 600;
  color: #fff;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.product-desc {
  font-size: 13px;
  color: #999;
  margin: 4px 0 8px;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.product-meta {
  display: flex;
  align-items: center;
  gap: 10px;
}

.product-price {
  color: #ff2d55;
  font-weight: 700;
  font-size: 16px;
}

.product-stock {
  font-size: 12px;
  color: #888;
}

.product-status {
  font-size: 12px;
  color: #35c759;
}

.product-status.off {
  color: #999;
}

.buy-btn {
  background: #ff2d55;
  border: none;
  color: #fff;
  padding: 10px 18px;
  border-radius: 20px;
  font-size: 14px;
  font-weight: 600;
  cursor: pointer;
  transition: opacity 0.2s;
}

.buy-btn:disabled {
  background: #555;
  cursor: not-allowed;
}

.product-actions {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.mini-btn {
  background: rgba(255, 255, 255, 0.08);
  border: none;
  color: #eee;
  padding: 8px 14px;
  border-radius: 10px;
  font-size: 13px;
  cursor: pointer;
  transition: background 0.2s;
}

.mini-btn:hover {
  background: rgba(255, 255, 255, 0.14);
}

.mini-btn.primary {
  background: #ff2d55;
  color: #fff;
}

.mini-btn.danger {
  color: #ff8a8a;
}

.create-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  background: linear-gradient(135deg, #ff0050, #ff2d55);
  border: none;
  color: #fff;
  padding: 12px;
  border-radius: 14px;
  font-size: 15px;
  font-weight: 600;
  cursor: pointer;
}

.order-subtabs {
  display: flex;
  gap: 8px;
}

.order-subtab {
  flex: 1;
  padding: 10px;
  border: none;
  border-radius: 10px;
  background: rgba(255, 255, 255, 0.04);
  color: #bbb;
  cursor: pointer;
  font-size: 14px;
}

.order-subtab.active {
  background: #ff2d55;
  color: #fff;
}

.order-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.order-card {
  background: #1a1a20;
  border: 1px solid rgba(255, 255, 255, 0.08);
  border-radius: 14px;
  padding: 14px;
}

.order-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}

.order-no {
  font-size: 12px;
  color: #666;
  font-family: monospace;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.order-status {
  font-size: 12px;
  font-weight: 600;
  padding: 4px 10px;
  border-radius: 12px;
}

.status-pending {
  background: rgba(255, 159, 10, 0.15);
  color: #ff9f0a;
}
.status-paid {
  background: rgba(53, 199, 89, 0.15);
  color: #35c759;
}
.status-cancelled {
  background: rgba(255, 255, 255, 0.08);
  color: #aaa;
}
.status-closed {
  background: rgba(255, 69, 58, 0.12);
  color: #ff453a;
}

.order-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 0;
  font-size: 14px;
}

.order-item-title {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.order-item-qty {
  color: #888;
}

.order-item-price {
  color: #ff2d55;
  font-weight: 600;
}

.order-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid rgba(255, 255, 255, 0.06);
}

.order-total {
  font-weight: 700;
}

.order-time {
  font-size: 12px;
  color: #666;
}

.order-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 10px;
}

.modal {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.6);
  display: flex;
  align-items: center;
  justify-content: center;
  z-index: 100;
  padding: 24px;
}

.modal-card {
  width: 100%;
  max-width: 400px;
  background: #1a1a20;
  border-radius: 16px;
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.modal-card h3 {
  margin: 0;
  font-size: 18px;
}

.form-input {
  width: 100%;
  height: 42px;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 10px;
  padding: 0 12px;
  color: #eee;
  font-size: 14px;
  box-sizing: border-box;
}

.form-textarea {
  width: 100%;
  background: rgba(255, 255, 255, 0.06);
  border: 1px solid rgba(255, 255, 255, 0.1);
  border-radius: 10px;
  padding: 10px 12px;
  color: #eee;
  font-size: 14px;
  resize: vertical;
  box-sizing: border-box;
}

.form-row {
  display: flex;
  gap: 10px;
  align-items: center;
}

.form-row .form-input {
  flex: 1;
}

.form-label {
  font-size: 14px;
  color: #bbb;
  white-space: nowrap;
}

.modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}

.buy-info {
  background: rgba(255, 255, 255, 0.04);
  border-radius: 12px;
  padding: 12px;
}

.buy-title {
  font-size: 15px;
  font-weight: 600;
  margin: 0 0 4px;
}

.buy-price {
  color: #ff2d55;
  font-weight: 700;
  margin: 0 0 4px;
}

.buy-stock {
  font-size: 13px;
  color: #999;
  margin: 0;
}

.toast {
  position: fixed;
  bottom: 24px;
  left: 50%;
  transform: translateX(-50%);
  background: rgba(0, 0, 0, 0.85);
  color: #fff;
  padding: 10px 18px;
  border-radius: 20px;
  font-size: 14px;
  z-index: 200;
  animation: fadeIn 0.2s ease;
}

@keyframes fadeIn {
  from {
    opacity: 0;
    transform: translateX(-50%) translateY(8px);
  }
  to {
    opacity: 1;
    transform: translateX(-50%) translateY(0);
  }
}

.loading-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 48px 0;
  color: #888;
  gap: 12px;
}

.spinner {
  width: 32px;
  height: 32px;
  border: 3px solid rgba(255, 255, 255, 0.1);
  border-top-color: #ff2d55;
  border-radius: 50%;
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.empty-state {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 48px 0;
  color: #888;
}

@media (min-width: 768px) {
  .mall-header,
  .mall-tabs,
  .mall-body {
    max-width: 720px;
    width: 100%;
    margin-left: auto;
    margin-right: auto;
  }
}
</style>
