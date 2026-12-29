// 端到端冒烟：对一个正在运行的服务按顺序走一遍核心链路，任何一步失败就停并指出是哪一步。
//
//	go run ./cmd/e2e                 # 默认打 http://localhost:8081
//	BASE_URL=http://localhost:8081 go run ./cmd/e2e
//
// 覆盖：健康探针 → 注册 / 登录 → 上传视频 → Feed → 播放上报 → 点赞 → 评论 → 关注 → 个人主页
// → 私信 + SSE 实时推送 → 搜索 → 登出后旧 token 失效 → 优雅关停（可选，SHUTDOWN=1）。
// 用户名带时间戳，重复执行不会撞车。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	base    = envOr("BASE_URL", "http://localhost:8081")
	client  = &http.Client{Timeout: 15 * time.Second}
	step    = 0
	token   string
	peerTok string
	myID    uint
	videoID uint
	stamp   = time.Now().UnixNano() % 1_000_000
)

func main() {
	fmt.Printf("target: %s\n", base)
	check("healthz", func() error { return expect("GET", "/healthz", "", nil, 200) })
	check("readyz", func() error { return expect("GET", "/readyz", "", nil, 200) })

	check("register", func() error {
		return expect("POST", "/api/v1/account/register", "", jsonBody(map[string]interface{}{"username": "e2e_a" + n(stamp), "password": "password123"}), 200, 201)
	})
	check("register peer", func() error {
		return expect("POST", "/api/v1/account/register", "", jsonBody(map[string]interface{}{"username": "e2e_b" + n(stamp), "password": "password123"}), 200, 201)
	})
	check("login", func() error {
		body, err := call("POST", "/api/v1/account/login", "", jsonBody(map[string]interface{}{"username": "e2e_a" + n(stamp), "password": "password123"}), 200)
		if err != nil {
			return err
		}
		token = str(body, "token")
		myID = uint(num(body, "account_id"))
		if token == "" || myID == 0 {
			return fmt.Errorf("login response missing token/account_id: %s", body)
		}
		return nil
	})
	check("login peer", func() error {
		body, err := call("POST", "/api/v1/account/login", "", jsonBody(map[string]interface{}{"username": "e2e_b" + n(stamp), "password": "password123"}), 200)
		if err != nil {
			return err
		}
		peerTok = str(body, "token")
		return nil
	})
	check("upload video", uploadVideo)
	check("feed latest", func() error {
		body, err := call("GET", "/api/v1/feed?limit=5", token, nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, fmt.Sprintf(`"video_id":%d`, videoID)) {
			return fmt.Errorf("uploaded video not in the latest feed: %s", body)
		}
		return nil
	})
	check("report view", func() error {
		body, err := call("POST", fmt.Sprintf("/api/v1/video/%d/view", videoID), peerTok, nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, `"counted":true`) {
			return fmt.Errorf("first view should be counted: %s", body)
		}
		return nil
	})
	check("like", func() error {
		return expect("POST", fmt.Sprintf("/api/v1/like/%d", videoID), peerTok, nil, 200)
	})
	check("like persisted", func() error {
		// 配置了消息队列时点赞是异步落库的：轮询直到消费者处理完，顺便验证队列链路是通的
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			body, err := call("GET", fmt.Sprintf("/api/v1/like/%d", videoID), peerTok, nil, 200)
			if err == nil && strings.Contains(body, `"is_liked":true`) {
				return nil
			}
			time.Sleep(200 * time.Millisecond)
		}
		return fmt.Errorf("like was not persisted within 5s")
	})
	check("unlike", func() error {
		return expect("DELETE", fmt.Sprintf("/api/v1/like/%d", videoID), peerTok, nil, 200)
	})
	check("comment", func() error {
		return expect("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), peerTok, jsonBody(map[string]interface{}{"content": "e2e comment with spaces"}), 200)
	})
	check("list comments", func() error {
		body, err := call("GET", fmt.Sprintf("/api/v1/comment/%d/list", videoID), "", nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, "e2e comment with spaces") {
			return fmt.Errorf("comment not listed: %s", body)
		}
		return nil
	})
	check("follow", func() error {
		return expect("POST", fmt.Sprintf("/api/v1/social/follow/%d", myID), peerTok, nil, 200)
	})
	check("profile", func() error {
		body, err := call("GET", fmt.Sprintf("/api/v1/social/profile/%d", myID), peerTok, nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, `"is_followed":true`) || !strings.Contains(body, `"video_count":1`) {
			return fmt.Errorf("profile should show follow state and video count: %s", body)
		}
		return nil
	})
	check("following feed", func() error {
		body, err := call("GET", "/api/v1/feed/following", peerTok, nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, `"is_following":true`) {
			return fmt.Errorf("following feed should mark is_following: %s", body)
		}
		return nil
	})

	// SSE：先订阅，再让对方发一条私信，应收到实时推送
	events := make(chan string, 8)
	check("subscribe SSE", func() error {
		req, _ := http.NewRequest("GET", base+"/api/v1/sse", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "text/event-stream")
		resp, err := (&http.Client{}).Do(req) // 不设超时：长连接
		if err != nil {
			return err
		}
		if resp.StatusCode != 200 {
			_ = resp.Body.Close()
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := resp.Body.Read(buf)
				if n > 0 {
					events <- string(buf[:n])
				}
				if err != nil {
					close(events)
					return
				}
			}
		}()
		time.Sleep(300 * time.Millisecond) // 给服务端一点时间登记连接
		return nil
	})
	check("send message", func() error {
		return expect("POST", "/api/v1/message/send", peerTok, jsonBody(map[string]interface{}{"receiver_id": myID, "content": "hello from e2e"}), 200)
	})
	check("receive SSE push", func() error {
		deadline := time.After(5 * time.Second)
		for {
			select {
			case chunk, ok := <-events:
				if !ok {
					return fmt.Errorf("sse stream closed before the message arrived")
				}
				if strings.Contains(chunk, "hello from e2e") {
					return nil
				}
			case <-deadline:
				return fmt.Errorf("no SSE push within 5s")
			}
		}
	})
	check("conversations", func() error {
		body, err := call("GET", "/api/v1/message/conversations", token, nil, 200)
		if err != nil {
			return err
		}
		if !strings.Contains(body, "hello from e2e") {
			return fmt.Errorf("conversation should carry the last message: %s", body)
		}
		return nil
	})

	check("search history", func() error {
		if err := expect("POST", "/api/v1/search/record", token, jsonBody(map[string]interface{}{"keyword": "e2e"}), 200); err != nil {
			return err
		}
		if err := expect("POST", "/api/v1/search/record", token, jsonBody(map[string]interface{}{"keyword": "e2e"}), 200); err != nil {
			return err
		}
		body, err := call("GET", "/api/v1/search/history", token, nil, 200)
		if err != nil {
			return err
		}
		if strings.Count(body, `"e2e"`) != 1 {
			return fmt.Errorf("same keyword should appear once in history: %s", body)
		}
		return nil
	})

	old := token
	check("logout", func() error { return expect("POST", "/api/v1/account/logout", token, nil, 200) })
	check("old token rejected", func() error {
		return expect("GET", "/api/v1/message/conversations", old, nil, 401)
	})
	check("metrics", func() error {
		metricsBase := envOr("METRICS_URL", "http://localhost:9090")
		resp, err := http.Get(metricsBase + "/metrics")
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || !strings.Contains(string(raw), "http_requests_total") {
			return fmt.Errorf("metrics endpoint: %d", resp.StatusCode)
		}
		return nil
	})

	if os.Getenv("SHUTDOWN") == "1" {
		check("graceful shutdown", func() error {
			// 由外部（docker stop / kill -TERM）触发；这里只等待进程退出后探针不可达
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) {
				resp, err := client.Get(base + "/healthz")
				if err != nil {
					return nil
				}
				_ = resp.Body.Close()
				time.Sleep(500 * time.Millisecond)
			}
			return fmt.Errorf("server still reachable after 30s")
		})
	}

	fmt.Printf("\nall %d steps passed\n", step)
}

// ---- 断言与请求辅助 ----

func check(name string, fn func() error) {
	step++
	if err := fn(); err != nil {
		fmt.Printf("%2d. ✗ %-22s %v\n", step, name, err)
		fmt.Printf("\nFAILED at step %d: %s\n", step, name)
		os.Exit(1)
	}
	fmt.Printf("%2d. ✓ %s\n", step, name)
}

func call(method, path, tok string, body []byte, want int) (string, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, base+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		return string(raw), fmt.Errorf("status %d, want %d: %s", resp.StatusCode, want, truncate(raw))
	}
	return string(raw), nil
}

func expect(method, path, tok string, body []byte, want ...int) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, _ := http.NewRequest(method, base+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	ok := false
	for _, w := range want {
		if resp.StatusCode == w {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("status %d, want %v: %s", resp.StatusCode, want, truncate(raw))
	}
	return nil
}

func uploadVideo() error {
	// 源码里在 testdata/，镜像里放在 /app/e2e-testdata
	sample, err := os.ReadFile("testdata/sample.mp4")
	if err != nil {
		if sample, err = os.ReadFile("e2e-testdata/sample.mp4"); err != nil {
			return fmt.Errorf("read sample: %w", err)
		}
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("title", "e2e sample")
	_ = w.WriteField("description", "uploaded by cmd/e2e")
	_ = w.WriteField("tags", "e2e")
	part, _ := w.CreateFormFile("video", "sample.mp4")
	_, _ = part.Write(sample)
	_ = w.Close()

	req, _ := http.NewRequest("POST", base+"/api/v1/video/upload", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return fmt.Errorf("status %d: %s", resp.StatusCode, truncate(raw))
	}
	videoID = uint(num(string(raw), "video_id"))
	if videoID == 0 {
		return fmt.Errorf("upload response without video_id: %s", raw)
	}
	return nil
}

func jsonBody(v interface{}) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

func str(raw string, key string) string {
	var m map[string]interface{}
	_ = json.Unmarshal([]byte(raw), &m)
	s, _ := m[key].(string)
	return s
}

func num(raw string, key string) float64 {
	var m map[string]interface{}
	_ = json.Unmarshal([]byte(raw), &m)
	f, _ := m[key].(float64)
	return f
}

func truncate(raw []byte) string {
	s := string(raw)
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

func n(v int64) string { return fmt.Sprintf("%d", v) }

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
