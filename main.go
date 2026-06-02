package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/getlantern/systray"
)

// Config 定义配置结构
type Config struct {
	AppName string `json:"app_name"`
	Port    string `json:"port"`
}

// 1. 嵌入静态资源
//
//go:embed all:static
var staticFiles embed.FS

//go:embed favicon.ico
var iconData []byte

var serverURL string

var appConfig Config

func init() {
	// 默认配置
	appConfig.AppName = "静态资源服务器"
	appConfig.Port = "8080"

	// 读取配置文件
	file, err := os.Open("config.json")
	if err == nil {
		defer file.Close()
		decoder := json.NewDecoder(file)
		err = decoder.Decode(&appConfig)
		if err != nil {
			fmt.Printf("解析配置文件失败: %v, 使用默认配置\n", err)
		}
	} else if os.IsNotExist(err) {
		// 配置文件不存在，创建并写入默认配置
		fmt.Println("未找到配置文件config.json，自动生成默认配置")
		file, createErr := os.Create("config.json")
		if createErr == nil {
			defer file.Close()
			encoder := json.NewEncoder(file)
			encoder.SetIndent("", "  ")
			if encodeErr := encoder.Encode(appConfig); encodeErr != nil {
				fmt.Printf("写入默认配置失败: %v\n", encodeErr)
			}
		} else {
			fmt.Printf("创建配置文件失败: %v\n", createErr)
		}
	} else {
		// 其他错误
		fmt.Printf("打开配置文件出错: %v\n", err)
	}
	serverURL = "http://localhost:" + appConfig.Port
}

func main() {
	systray.Run(onReady, onExit)
}

func onReady() {
	// 设置托盘图标和提示
	systray.SetIcon(iconData)
	systray.SetTitle(appConfig.AppName)
	systray.SetTooltip(appConfig.AppName)

	// 添加菜单项
	mStart := systray.AddMenuItem("启动程序", "在浏览器中打开")
	mQuit := systray.AddMenuItem("退出", "退出程序")

	// 启动 HTTP 服务器
	go startServer()

	// 自动打开浏览器
	openBrowser(serverURL)

	// 处理菜单事件
	go func() {
		for {
			select {
			case <-mStart.ClickedCh:
				openBrowser(serverURL)
			case <-mQuit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

func onExit() {
	// 清理工作（如果有）
}

func startServer() {
	// 使用 fs.Sub 获取 static 子目录作为文件系统的根
	// 这样可以省去 /static/ 前缀，直接在根路径访问
	staticFS, err := fs.Sub(staticFiles, "static")
	if err != nil {
		fmt.Printf("获取静态资源目录失败: %v\n", err)
		return
	}

	// 创建文件服务器
	fileServer := http.FileServer(http.FS(staticFS))

	// 使用自定义 handler 包装文件服务器，添加 SPA fallback
	// 解决直接访问 URL 路径导致 404 的问题（如 /dashboard 这样的前端路由）
	http.Handle("/", spaHandler(staticFS, fileServer))

	// 启动服务器
	if err := http.ListenAndServe(":"+appConfig.Port, nil); err != nil {
		fmt.Printf("服务器启动失败: %v\n", err)
	}
}

// spaHandler 为 SPA 应用提供 fallback 支持。
// 当请求的文件不存在时（前端路由如 /dashboard），返回 index.html，
// 由前端路由库（React Router / Vue Router 等）处理实际路由逻辑。
func spaHandler(staticFS fs.FS, fileServer http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 只处理 GET 和 HEAD 请求，其他方法（POST/PUT/DELETE 等）走默认逻辑
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			fileServer.ServeHTTP(w, r)
			return
		}

		// 清理请求路径，防止目录遍历攻击
		upath := r.URL.Path
		if !strings.HasPrefix(upath, "/") {
			upath = "/" + upath
		}
		cleanPath := path.Clean(upath)

		// 如果请求的是目录，尝试访问该目录下的 index.html
		if strings.HasSuffix(cleanPath, "/") {
			if _, err := fs.Stat(staticFS, strings.TrimPrefix(cleanPath, "/")+"index.html"); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		} else {
			// 如果请求的路径看起来像文件（有扩展名），直接交给文件服务器
			// 这样真正的静态资源（.js/.css/.png 等）请求失败时会返回 404
			if hasFileExtension(cleanPath) {
				fileServer.ServeHTTP(w, r)
				return
			}

			// 如果请求的文件存在，直接交给文件服务器
			if _, err := fs.Stat(staticFS, strings.TrimPrefix(cleanPath, "/")); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// SPA fallback：所有未匹配的路由都返回 index.html
		// 使用自定义 ServeFile，绕过 FileServer 的目录列表检查
		indexBytes, err := fs.ReadFile(staticFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}

		// 设置内容类型为 HTML
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(indexBytes)))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write(indexBytes)
	})
}

// hasFileExtension 判断路径是否包含文件扩展名
// 用于区分静态资源请求（/assets/app.js）和前端路由请求（/dashboard）
func hasFileExtension(p string) bool {
	// 取路径最后一段
	base := path.Base(p)
	// 如果包含点号且点号不在开头，认为是有扩展名
	idx := strings.LastIndex(base, ".")
	return idx > 0
}

func openBrowser(url string) {
	cmd := exec.Command("cmd", "/c", "start", url)
	cmd.Start()
}
