package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"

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

	// 将所有请求都交给文件服务器处理
	// http.FileServer 会自动处理 index.html 等逻辑
	http.Handle("/", fileServer)

	// 启动服务器
	if err := http.ListenAndServe(":"+appConfig.Port, nil); err != nil {
		fmt.Printf("服务器启动失败: %v\n", err)
	}
}

func openBrowser(url string) {
	cmd := exec.Command("cmd", "/c", "start", url)
	cmd.Start()
}
