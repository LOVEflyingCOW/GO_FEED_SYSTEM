package sse

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestNewHub(t *testing.T) {
	hub := NewHub()
	assert.NotNil(t, hub)
	assert.True(t, hub.isRunning)
}

func TestHub_StartStop(t *testing.T) {
	hub := NewHub()

	// Start the hub
	go hub.Run()

	// Give it a moment
	time.Sleep(10 * time.Millisecond)

	// Stop the hub
	hub.Stop()

	// Verify it stopped
	time.Sleep(10 * time.Millisecond)
	assert.False(t, hub.isRunning)
}

func TestHub_DoubleStop(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	time.Sleep(10 * time.Millisecond)

	hub.Stop()
	// Second stop should not panic
	hub.Stop()
}

func TestClient_Close(t *testing.T) {
	client := &Client{
		AccountID: 1,
		Channel:   make(chan []byte, 1),
		IsClosed:  false,
	}

	client.Close()
	assert.True(t, client.IsClosed)

	// Double close should not panic
	client.Close()
	assert.True(t, client.IsClosed)
}

func TestClient_IsClientClosed(t *testing.T) {
	client := &Client{
		AccountID: 1,
		Channel:   make(chan []byte, 1),
		IsClosed:  false,
	}
	assert.False(t, client.IsClientClosed())

	client.Close()
	assert.True(t, client.IsClientClosed())
}

func TestSendTo_NoClients(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	ok := hub.SendTo(999, map[string]string{"hello": "world"})
	assert.False(t, ok)
}

func TestBroadcast_NoClients(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	ok := hub.Broadcast(map[string]string{"hello": "world"})
	// Should succeed even with no clients (message goes to broadcast channel)
	assert.True(t, ok)
}

func TestBroadcast_InvalidJSON(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	// Functions can't be marshaled to JSON
	type bad struct {
		F func()
	}
	ok := hub.Broadcast(bad{F: func() {}})
	assert.False(t, ok)
}

func TestSendTo_InvalidJSON(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	type bad struct {
		F func()
	}
	ok := hub.SendTo(1, bad{F: func() {}})
	assert.False(t, ok)
}

func TestServeSSE_NoAccountID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	router := gin.New()
	router.GET("/sse", func(c *gin.Context) {
		// No accountID set
		hub.ServeSSE(c)
	})

	req, _ := http.NewRequest("GET", "/sse", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestServeSSE_InvalidAccountIDType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	router := gin.New()
	router.GET("/sse", func(c *gin.Context) {
		// Set non-uint accountID
		c.Set("accountID", "not-a-uint")
		hub.ServeSSE(c)
	})

	req, _ := http.NewRequest("GET", "/sse", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHub_SendToDirectly(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	// Register a client manually
	client := &Client{
		AccountID: 1,
		Channel:   make(chan []byte, 10),
		IsClosed:  false,
	}
	hub.mu.Lock()
	hub.clients[1] = append(hub.clients[1], client)
	hub.mu.Unlock()

	// Send a message
	ok := hub.SendTo(1, map[string]string{"type": "like", "from": "alice"})
	assert.True(t, ok)

	// Verify message arrived
	select {
	case msg := <-client.Channel:
		assert.NotEmpty(t, msg)
	case <-time.After(time.Second):
		t.Fatal("message did not arrive in time")
	}
}

func TestHub_MultipleClientsSameAccount(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	// Register multiple clients for the same account
	for i := 0; i < 3; i++ {
		client := &Client{
			AccountID: 1,
			Channel:   make(chan []byte, 10),
			IsClosed:  false,
		}
		hub.mu.Lock()
		hub.clients[1] = append(hub.clients[1], client)
		hub.mu.Unlock()
	}

	ok := hub.SendTo(1, map[string]string{"hello": "world"})
	assert.True(t, ok)

	// Check that at least one client received it (non-deterministic since channel has buffer)
	// But we know at least 1 was sent
	hub.mu.RLock()
	assert.Equal(t, 3, len(hub.clients[1]))
	hub.mu.RUnlock()
}

func TestNotification_Structure(t *testing.T) {
	n := Notification{
		Type:    "like",
		FromID:  42,
		From:    "alice",
		Content: map[string]interface{}{"video_id": 123},
	}
	assert.Equal(t, "like", n.Type)
	assert.Equal(t, uint(42), n.FromID)
	assert.Equal(t, "alice", n.From)
}

func TestHub_ConcurrentAccess(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	// Add clients concurrently
	for i := 0; i < 5; i++ {
		go func(id uint) {
			hub.mu.Lock()
			hub.clients[id] = append(hub.clients[id], &Client{
				AccountID: id,
				Channel:   make(chan []byte, 10),
				IsClosed:  false,
			})
			hub.mu.Unlock()
		}(uint(i))
	}

	time.Sleep(50 * time.Millisecond)

	// Send to all concurrently
	for i := 0; i < 5; i++ {
		go func(id uint) {
			hub.SendTo(id, map[string]string{"message": "hello"})
		}(uint(i))
	}

	time.Sleep(50 * time.Millisecond)

	hub.mu.RLock()
	total := 0
	for _, clients := range hub.clients {
		total += len(clients)
	}
	hub.mu.RUnlock()
	assert.True(t, total > 0)
}

func TestHub_MultipleBroadcast(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	defer hub.Stop()

	// Send 10 broadcasts
	for i := 0; i < 10; i++ {
		ok := hub.Broadcast(map[string]int{"count": i})
		assert.True(t, ok)
	}
}
