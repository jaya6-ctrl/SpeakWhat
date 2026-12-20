// speakwhat 冒烟测试客户端：对运行中的后端做端到端功能验证。
//
// 用法：先启动后端（go run ./cmd/server），准备两个未使用的邀请码，再执行：
//
//	go run ./cmd/smoke <邀请码A> <邀请码B>
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	baseURL = "http://localhost:8080"
	wsBase  = "ws://localhost:8080/ws"
)

var (
	failed int
	passed int
)

func check(ok bool, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if ok {
		passed++
		fmt.Printf("PASS  %s\n", msg)
	} else {
		failed++
		fmt.Printf("FAIL  %s\n", msg)
	}
}

func must(err error, what string) {
	if err != nil {
		fmt.Printf("ERROR %s: %v\n", what, err)
		os.Exit(1)
	}
}

type apiResp struct {
	status int
	body   map[string]any
}

func api(method, path, token string, body any) apiResp {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, baseURL+path, rd)
	must(err, "new request "+path)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	must(err, "do "+path)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return apiResp{status: resp.StatusCode, body: m}
}

func str(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

type wsMsg struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type chatMsg struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	Nickname  string `json:"nickname"`
	Type      string `json:"type"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type sysMsg struct {
	Content string `json:"content"`
}

type presenceUser struct {
	UserID     string `json:"user_id"`
	Nickname   string `json:"nickname"`
	Role       string `json:"role"`
	Muted      bool   `json:"muted"`
	VoiceMuted bool   `json:"voice_muted"`
}

type presencePayload struct {
	OnlineCount int            `json:"online_count"`
	Users       []presenceUser `json:"users"`
}

type hostChanged struct {
	HostUserID string `json:"host_user_id"`
}

func wsConnect(roomToken string) *websocket.Conn {
	url := wsBase + "?token=" + roomToken
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	must(err, "dial ws")
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	return conn
}

func readMsg(conn *websocket.Conn) (wsMsg, bool) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return wsMsg{}, false
		}
		var m wsMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		return m, true
	}
}

// waitFor 读取消息直到出现指定类型（或超时）。
func waitFor(conn *websocket.Conn, want string, timeout time.Duration) (wsMsg, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m, ok := readMsg(conn)
		if !ok {
			return wsMsg{}, false
		}
		if m.Type == want {
			return m, true
		}
	}
	return wsMsg{}, false
}

// waitChat 等待一条来自指定用户、内容匹配的聊天消息。
func waitChat(conn *websocket.Conn, userID, content string, timeout time.Duration) (chatMsg, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m, ok := readMsg(conn)
		if !ok {
			return chatMsg{}, false
		}
		if m.Type != "chat" {
			continue
		}
		var c chatMsg
		if json.Unmarshal(m.Payload, &c) != nil {
			continue
		}
		if c.Content == content && (userID == "" || c.UserID == userID) {
			return c, true
		}
	}
	return chatMsg{}, false
}

// waitPresence 等待在线人数达到 n。
func waitPresence(conn *websocket.Conn, n int, timeout time.Duration) (presencePayload, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m, ok := readMsg(conn)
		if !ok {
			return presencePayload{}, false
		}
		if m.Type != "presence" {
			continue
		}
		var p presencePayload
		if json.Unmarshal(m.Payload, &p) != nil {
			continue
		}
		if p.OnlineCount == n {
			return p, true
		}
	}
	return presencePayload{}, false
}

func waitSys(conn *websocket.Conn, substr string, timeout time.Duration) (sysMsg, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m, ok := readMsg(conn)
		if !ok {
			return sysMsg{}, false
		}
		if m.Type != "system" {
			continue
		}
		var s sysMsg
		if json.Unmarshal(m.Payload, &s) != nil {
			continue
		}
		if strings.Contains(s.Content, substr) {
			return s, true
		}
	}
	return sysMsg{}, false
}

func send(conn *websocket.Conn, msgType string, payload any) {
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	data, _ := json.Marshal(map[string]any{"type": msgType, "payload": payload})
	must(conn.WriteMessage(websocket.TextMessage, data), "ws send "+msgType)
}

func presenceRole(p presencePayload, userID string) string {
	for _, u := range p.Users {
		if u.UserID == userID {
			return u.Role
		}
	}
	return ""
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/smoke <unused-invite-code-A> <unused-invite-code-B>")
		os.Exit(2)
	}
	codeA, codeB := os.Args[1], os.Args[2]
	ts := time.Now().Unix()
	userA := fmt.Sprintf("smoke_a_%d", ts)
	userB := fmt.Sprintf("smoke_b_%d", ts)
	nickA := fmt.Sprintf("冒烟房主%d", ts%100000)
	nickB := fmt.Sprintf("冒烟成员%d", ts%100000)
	pass := "SmokePass123"

	fmt.Println("== 1. 注册与邀请码 ==")

	// 用户 A 使用第一个邀请码注册
	r := api("POST", "/api/auth/register", "", map[string]any{
		"invite_code": codeA, "username": userA, "password": pass, "nickname": nickA,
	})
	check(r.status == 201, "用户A注册成功 (status=%d)", r.status)
	tokenA := str(r.body, "token")
	refreshA := str(r.body, "refresh_token")
	userID_A := str(r.body["user"].(map[string]any), "id")

	// 邀请码复用被拒绝
	r = api("POST", "/api/auth/register", "", map[string]any{
		"invite_code": codeA, "username": userA + "x", "password": pass, "nickname": "重复",
	})
	check(r.status == 400 && strings.Contains(str(r.body, "error"), "invite"), "邀请码复用被拒 (status=%d)", r.status)

	// 用户 B 使用第二个邀请码注册
	r = api("POST", "/api/auth/register", "", map[string]any{
		"invite_code": codeB, "username": userB, "password": pass, "nickname": nickB,
	})
	check(r.status == 201, "用户B注册成功 (status=%d)", r.status)
	tokenB := str(r.body, "token")
	userID_B := str(r.body["user"].(map[string]any), "id")

	fmt.Println("== 2. 登录与 refresh token ==")

	r = api("POST", "/api/auth/login", "", map[string]any{"username": userA, "password": "WrongPass123"})
	check(r.status == 401, "错误密码登录被拒 (status=%d)", r.status)

	r = api("POST", "/api/auth/login", "", map[string]any{"username": userA, "password": pass})
	check(r.status == 200, "用户A登录成功 (status=%d)", r.status)

	// refresh 轮换：旧 token 立即失效
	oldRefresh := refreshA
	r = api("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": oldRefresh})
	check(r.status == 200 && str(r.body, "token") != "", "refresh 轮换成功 (status=%d)", r.status)
	newRefresh := str(r.body, "refresh_token")
	r = api("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": oldRefresh})
	check(r.status == 401, "旧 refresh token 轮换后失效 (status=%d)", r.status)

	// 登出吊销
	r = api("POST", "/api/auth/logout", "", map[string]any{"refresh_token": newRefresh})
	check(r.status == 200, "登出吊销 refresh token (status=%d)", r.status)
	r = api("POST", "/api/auth/refresh", "", map[string]any{"refresh_token": newRefresh})
	check(r.status == 401, "登出后的 refresh token 不可再用 (status=%d)", r.status)

	// 重新登录拿可用 token
	r = api("POST", "/api/auth/login", "", map[string]any{"username": userA, "password": pass})
	check(r.status == 200, "用户A重新登录 (status=%d)", r.status)
	tokenA = str(r.body, "token")

	// 通过前端 Vite 代理（5173）验证前后端链路
	resp, err := http.Post("http://localhost:5173/api/auth/login", "application/json",
		bytes.NewBufferString(fmt.Sprintf(`{"username":%q,"password":%q}`, userB, pass)))
	must(err, "proxy login")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	check(resp.StatusCode == 200, "前端代理 → 后端登录链路通 (status=%d)", resp.StatusCode)
	_ = raw

	fmt.Println("== 3. 创建/加入房间 ==")

	r = api("POST", "/api/rooms", tokenA, map[string]any{"name": "冒烟测试房", "password": "room1234"})
	check(r.status == 201, "用户A创建带密码房间 (status=%d)", r.status)
	roomNumber := str(r.body, "room_number")
	check(len(roomNumber) == 6, "房间号为6位数字 (%s)", roomNumber)

	r = api("POST", "/api/rooms/join", tokenB, map[string]any{"room_number": "999999"})
	check(r.status == 404, "不存在的房间号返回404 (status=%d)", r.status)

	r = api("POST", "/api/rooms/join", tokenB, map[string]any{"room_number": roomNumber, "password": "wrong"})
	check(r.status == 403, "错误房间密码被拒 (status=%d)", r.status)

	r = api("POST", "/api/rooms/join", tokenB, map[string]any{"room_number": roomNumber, "password": "room1234"})
	check(r.status == 200 && str(r.body, "role") == "participant", "用户B正确密码进房 (status=%d role=%s)", r.status, str(r.body, "role"))
	roomTokenB := str(r.body, "room_token")
	lkToken := str(r.body, "livekit_token")
	check(lkToken != "", "进房返回 livekit_token")

	r = api("POST", "/api/rooms/join", tokenA, map[string]any{"room_number": roomNumber, "password": "room1234"})
	check(r.status == 200 && str(r.body, "role") == "host", "用户A以房主身份进房 (status=%d role=%s)", r.status, str(r.body, "role"))
	roomTokenA := str(r.body, "room_token")

	fmt.Println("== 4. WebSocket 文字聊天与房主权限 ==")

	connA := wsConnect(roomTokenA)
	defer connA.Close()
	connB := wsConnect(roomTokenB)
	defer connB.Close()

	// 双方收到在线人数=2 的 presence
	pa, ok := waitPresence(connA, 2, 8*time.Second)
	check(ok, "房主收到 presence(2人)")
	pb, ok := waitPresence(connB, 2, 8*time.Second)
	check(ok && presenceRole(pb, userID_A) == "host" && presenceRole(pb, userID_B) == "participant",
		"成员收到 presence，角色正确 (A=%s B=%s)", presenceRole(pb, userID_A), presenceRole(pb, userID_B))
	_ = pa

	// A 发聊天，B 收到
	send(connA, "chat", map[string]any{"content": "房主你好，这是第一条"})
	c, ok := waitChat(connB, userID_A, "房主你好，这是第一条", 5*time.Second)
	check(ok && c.Nickname == nickA, "B收到A的聊天消息 (nick=%s)", c.Nickname)

	// B 发聊天，A 收到
	send(connB, "chat", map[string]any{"content": "成员收到，第二条"})
	_, ok = waitChat(connA, userID_B, "成员收到，第二条", 5*time.Second)
	check(ok, "A收到B的聊天消息")

	// 文字禁言
	send(connA, "mute", map[string]any{"user_id": userID_B, "muted": true})
	_, ok = waitSys(connB, "已被禁言", 5*time.Second)
	check(ok, "B收到禁言系统提示")
	send(connB, "chat", map[string]any{"content": "被禁言时发送"})
	_, ok = waitSys(connB, "你已被禁言", 5*time.Second)
	check(ok, "被禁言的B发送消息被拦截")

	// 解除禁言
	send(connA, "mute", map[string]any{"user_id": userID_B, "muted": false})
	_, ok = waitSys(connB, "解除禁言", 5*time.Second)
	check(ok, "B收到解除禁言提示")
	send(connB, "chat", map[string]any{"content": "解除禁言后发送"})
	_, ok = waitChat(connA, userID_B, "解除禁言后发送", 5*time.Second)
	check(ok, "解除禁言后B可正常发言")

	// 语音禁麦（对方未连麦 → 按设计返回失败提示）
	send(connA, "voice_mute", map[string]any{"user_id": userID_B, "muted": true})
	_, ok = waitSys(connA, "禁麦操作失败，请确认对方已连麦", 5*time.Second)
	check(ok, "未连麦时语音禁麦返回失败提示（符合设计）")

	// 转移房主
	send(connA, "transfer_host", map[string]any{"user_id": userID_B})
	hcA, okA := waitFor(connA, "host_changed", 5*time.Second)
	_, okB := waitFor(connB, "host_changed", 5*time.Second)
	var hcA2 hostChanged
	_ = json.Unmarshal(hcA.Payload, &hcA2)
	check(okA && okB && hcA2.HostUserID == userID_B, "双方收到 host_changed，新房主为B")
	_, ok = waitSys(connB, "房主已变更", 5*time.Second)
	check(ok, "B收到房主变更系统提示")

	// 原房主A已不是房主：禁言 B 应被忽略，B 仍能发言
	send(connA, "mute", map[string]any{"user_id": userID_B, "muted": true})
	send(connB, "chat", map[string]any{"content": "原房主无权禁言"})
	_, ok = waitChat(connA, userID_B, "原房主无权禁言", 5*time.Second)
	check(ok, "非房主发起禁言被忽略")

	// 新房主 B 踢出 A
	send(connB, "kick", map[string]any{"user_id": userID_A})
	_, _, err = connA.ReadMessage()
	closeCode := -1
	closeReason := ""
	if err != nil {
		if ce, okErr := err.(*websocket.CloseError); okErr {
			closeCode = ce.Code
			closeReason = ce.Text
		}
	}
	check(closeCode == websocket.ClosePolicyViolation && closeReason == "你已被移出房间",
		"A被踢出房间 (code=%d reason=%s)", closeCode, closeReason)
	_, ok = waitSys(connB, "被移出房间", 5*time.Second)
	check(ok, "房主B收到踢人系统提示")

	// B 房间内只剩 1 人
	_, ok = waitPresence(connB, 1, 5*time.Second)
	check(ok, "A离开后在线人数降为1")

	fmt.Printf("\n结果: %d 通过, %d 失败\n", passed, failed)
	if failed > 0 {
		os.Exit(1)
	}
}
