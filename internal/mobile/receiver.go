// Package mobile 提供局域网内可信临时上传服务（纯 Go，随机路由与严格大小/像素/数量防护）。
package mobile

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	MaxFileBytes  int64 = 20 * 1024 * 1024
	MaxTotalBytes int64 = 512 * 1024 * 1024
	MaxFiles            = 160
	MaxPixels     int64 = 64_000_000
)

const uploadHTML = `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1">
<title>纸羽作业上传</title><style>body{font:18px sans-serif;margin:8%;color:#0e232b}input,button{font-size:18px;max-width:100%}button{background:#0f766e;color:white;border:none;padding:14px 20px;border-radius:8px}</style>
<h2>纸羽 · 作业上传</h2>请按顺序拍摄或选择试卷照片，双面请交替选择正面和背面。<p>
<input id=f type=file accept="image/jpeg,image/png" multiple><p><button id=b>发送到电脑</button><p id=s></p>
<script>
const file=document.querySelector('#f'),btn=document.querySelector('#b'),s=document.querySelector('#s');
btn.onclick=async()=>{btn.disabled=true;try{for(const img of file.files){s.textContent='正在发送 '+img.name;const r=await fetch(location.pathname,{method:'POST',body:img});if(!r.ok)throw Error();s.textContent='电脑已收到 '+await r.text()+' 面';}}catch(e){s.textContent='上传中断，仅支持 20 MB 以内 JPEG/PNG。';}finally{btn.disabled=false;file.value='';}};
</script>`

// Receiver 为仅接受 JPEG/PNG 上传的临时局域网 HTTP 服务。
type Receiver struct {
	folder   string
	route    string
	url      string
	server   *http.Server
	listener net.Listener

	mu      sync.Mutex
	files   []string
	total   int64
	onFiles func([]string)
}

// SetOnFiles 注册每当收到新照片时的回调（参数为当前文件列表快照）。
func (r *Receiver) SetOnFiles(fn func([]string)) {
	r.mu.Lock()
	r.onFiles = fn
	r.mu.Unlock()
}

// Start 启动临时随机路由上传服务。host 传入局域网 IP 或 "127.0.0.1"。
func Start(host, folder string) (*Receiver, error) {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, err
	}
	route := "/" + base64.RawURLEncoding.EncodeToString(tokenBytes)

	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return nil, err
	}
	r := &Receiver{
		folder:   folder,
		route:    route,
		url:      fmt.Sprintf("http://%s%s", ln.Addr().String(), route),
		listener: ln,
	}
	mux := http.NewServeMux()
	mux.HandleFunc(route, r.handle)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	r.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
	}
	go func() {
		_ = r.server.Serve(ln)
	}()
	return r, nil
}

// URL 返回包含随机路径的一次性上传地址。
func (r *Receiver) URL() string { return r.url }

// Files 返回已接收图像路径快照。
func (r *Receiver) Files() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.files))
	copy(out, r.files)
	return out
}

// Close 优雅停止临时上传服务。
func (r *Receiver) Close(ctx context.Context) error {
	return r.server.Shutdown(ctx)
}

func (r *Receiver) handle(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != r.route {
		http.NotFound(w, req)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	switch req.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(uploadHTML))
	case http.MethodPost:
		r.handleUpload(w, req)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (r *Receiver) handleUpload(w http.ResponseWriter, req *http.Request) {
	if req.ContentLength <= 0 || req.ContentLength > MaxFileBytes {
		http.Error(w, "file size invalid", http.StatusRequestEntityTooLarge)
		return
	}
	// 流式写入临时文件，避免把最多 20MB 的请求体整块读入内存。
	tmp, err := os.CreateTemp(r.folder, ".upload-*")
	if err != nil {
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if tmp != nil {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	body := http.MaxBytesReader(w, req.Body, MaxFileBytes)
	written, err := io.Copy(tmp, body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "write failed", http.StatusInternalServerError)
		}
		return
	}
	if written <= 0 || written > MaxFileBytes {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err := tmp.Close(); err != nil {
		tmp = nil
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	tmp = nil

	// 只读取图像头校验真实格式与像素上限，防止解压炸弹或伪造扩展名。
	f, err := os.Open(tmpName)
	if err != nil {
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	cfg, format, err := image.DecodeConfig(f)
	_ = f.Close()
	if err != nil || (format != "jpeg" && format != "png") {
		http.Error(w, "only valid JPEG/PNG supported", http.StatusBadRequest)
		return
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		http.Error(w, "image dimensions exceed safety limit", http.StatusBadRequest)
		return
	}

	ext := ".jpg"
	if format == "png" {
		ext = ".png"
	}

	r.mu.Lock()
	if len(r.files) >= MaxFiles || r.total+written > MaxTotalBytes {
		r.mu.Unlock()
		http.Error(w, "upload quota exceeded", http.StatusRequestEntityTooLarge)
		return
	}
	filename := filepath.Join(r.folder, fmt.Sprintf("%03d%s", len(r.files), ext))
	if err := os.Rename(tmpName, filename); err != nil {
		r.mu.Unlock()
		http.Error(w, "write failed", http.StatusInternalServerError)
		return
	}
	committed = true
	r.files = append(r.files, filename)
	r.total += written
	count := len(r.files)
	cb := r.onFiles
	var snapshot []string
	if cb != nil {
		snapshot = make([]string, len(r.files))
		copy(snapshot, r.files)
	}
	r.mu.Unlock()
	if cb != nil {
		cb(snapshot)
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(w, "%d", count)
}
