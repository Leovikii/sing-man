package main

import (
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

//go:embed all:frontend/dist
var bundle embed.FS

//go:embed assets/tray.png
var trayIcon []byte

//go:embed assets/tray-stopped.png
var trayStoppedIcon []byte

//go:embed assets/tray-proxy.png
var trayProxyIcon []byte

//go:embed assets/tray-tun.png
var trayTUNIcon []byte

//go:embed assets/tray-mixed.png
var trayMixedIcon []byte

func trayModeIcon(mode string) []byte {
	switch mode {
	case "proxy":
		return trayProxyIcon
	case "tun":
		return trayTUNIcon
	case "mixed":
		return trayMixedIcon
	case "running":
		return trayIcon
	default:
		return trayStoppedIcon
	}
}

var version = "dev"
var browserTestArg string

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--uwp-exemptions" {
		if err := runUWPHelper(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("Sing Man " + version)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--verify-install" {
		if _, err := bundle.ReadFile("frontend/dist/index.html"); err != nil {
			os.Exit(1)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user, err := sessionUser()
	if err != nil {
		log.Fatal(err)
	}
	startElevated := len(os.Args) > 1 && os.Args[1] == "--start-core"
	if startElevated {
		if len(os.Args) != 4 || os.Args[2] != user || !windows.GetCurrentProcessToken().IsElevated() {
			log.Fatal("elevated launch requires the same Windows user")
		}
		id, err := hex.DecodeString(os.Args[3])
		if err != nil || len(id) != 16 {
			log.Fatal("invalid elevation handoff")
		}
		if err := acceptElevatedHandoff(user, os.Args[3]); err != nil {
			log.Fatal(err)
		}
	}
	instance := user
	if port, ok := strings.CutPrefix(browserTestArg, "--remote-debugging-port="); ok {
		instance += "-qa-" + port
	}
	name, _ := windows.UTF16PtrFromString(`Local\SingMan-` + instance)
	attributes, err := windowIPCAttributes(user)
	if err != nil {
		log.Fatal(err)
	}
	lock, err := windows.CreateMutex(attributes, false, name)
	if lock == 0 {
		log.Fatal(err)
	}
	defer windows.CloseHandle(lock)
	if len(os.Args) == 2 && (os.Args[1] == "--request-quit" || os.Args[1] == "--prepare-uninstall") {
		if err := requestQuit(lock, instance); err != nil {
			log.Fatal(err)
		}
		if os.Args[1] == "--prepare-uninstall" {
			root, err := os.UserCacheDir()
			if err != nil {
				log.Fatal(err)
			}
			backend := Backend{dir: filepath.Join(root, "Sing Man"), proxyKey: internetSettings}
			if err := backend.restoreProxy(); err != nil {
				if errors.Is(err, errSavedProxy) {
					log.Print("Saved proxy settings are invalid. System proxy settings could not be restored.")
					os.Exit(2) // The installer warns and continues removing application data.
				}
				log.Fatal(err)
			}
		}
		return
	}
	var timeout uint32
	if startElevated {
		timeout = 15000
	}
	status, err := windows.WaitForSingleObject(lock, timeout)
	if err != nil || (status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED) {
		if !startElevated {
			signalWindow(instance, "show")
		}
		return
	}
	defer windows.ReleaseMutex(lock)
	root, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	backend, err := newBackend(filepath.Join(root, "Sing Man"))
	if err != nil {
		log.Fatal(err)
	}
	if err := backend.restoreProxy(); err != nil {
		backend.status = "recoveryFailed"
	}
	if err := backend.startDashboardHost(); err != nil {
		log.Fatal(err)
	}
	assets, err := fs.Sub(bundle, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	windowOptions := application.WindowsOptions{WebviewUserDataPath: filepath.Join(backend.dir, "webview"), DisableQuitOnLastWindowClosed: true}
	if browserTestArg != "" {
		windowOptions.AdditionalBrowserArgs = []string{browserTestArg}
	}
	app := application.New(application.Options{
		Name:       "Sing Man",
		Icon:       trayIcon,
		Assets:     application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		Services:   []application.Service{application.NewService(backend)},
		OnShutdown: backend.shutdown,
		Windows:    windowOptions,
	})
	backend.app = app
	autostart := len(os.Args) == 2 && os.Args[1] == "--autostart"
	var quitting atomic.Bool
	backend.quit = func() {
		if quitting.Swap(true) {
			return
		}
		application.InvokeSync(backend.saveWindowPlacement)
		app.Quit()
	}
	var creatingWindow bool
	show := func() {
		application.InvokeAsync(func() {
			if quitting.Load() {
				return
			}
			if backend.windowClosing.Load() {
				backend.reopenWindow = true
				return
			}
			if creatingWindow {
				return
			}
			if window := backend.window.Load(); window != nil {
				window.UnMinimise()
				window.Show()
				window.Focus()
				return
			}
			creatingWindow = true
			defer func() { creatingWindow = false }()
			window := app.Window.NewWithOptions(application.WebviewWindowOptions{
				Title: "Sing Man", Width: 1040, Height: 720, MinWidth: 320, MinHeight: 350, Frameless: true,
				BackgroundType: application.BackgroundTypeTranslucent,
				Windows:        application.WindowsWindow{BackdropType: application.Mica},
			})
			backend.window.Store(window)
			window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
				if !quitting.Load() && !backend.windowClosing.Load() && backend.window.Load() == window {
					event.Cancel()
					app.Event.Emit("sing-man:window-close-request")
				}
			})
			var ready atomic.Bool
			rememberBounds := func(*application.WindowEvent) {
				if ready.Load() && backend.window.Load() == window && !quitting.Load() {
					backend.rememberWindowBounds(window)
				}
			}
			window.OnWindowEvent(events.Common.WindowDidMove, rememberBounds)
			window.OnWindowEvent(events.Common.WindowDidResize, rememberBounds)
			window.OnWindowEvent(events.Common.WindowRuntimeReady, func(event *application.WindowEvent) {
				if backend.window.Load() == window {
					backend.restoreWindowPlacement(window)
					ready.Store(true)
					rememberBounds(event)
				}
			})
		})
	}
	backend.showWindow = show
	tray := app.SystemTray.New()
	tray.SetTooltip("Sing Man")
	tray.SetIcon(trayStoppedIcon)
	tray.OnClick(show)
	menu := app.Menu.New()
	menu.Add("Sing Man").OnClick(func(*application.Context) { show() })
	trayAction := func(kind string) func(*application.Context) {
		return func(*application.Context) {
			go func() {
				result, err := backend.Execute(Command{Kind: kind})
				var problem string
				if err != nil {
					problem = err.Error()
				} else if notice, ok := result["notice"].(map[string]any); ok {
					message, _ := notice["message"].(map[string]string)
					problem = message["text"]
				}
				if problem != "" {
					backend.mu.Lock()
					backend.trayError = problem
					backend.mu.Unlock()
					show()
				}
				backend.notify()
			}()
		}
	}
	start := menu.Add("Start").OnClick(trayAction("start"))
	stop := menu.Add("Stop").OnClick(trayAction("stop"))
	restart := menu.Add("Restart").OnClick(trayAction("restart"))
	exit := menu.Add("Exit").OnClick(func(*application.Context) { backend.quit() })
	tray.SetMenu(menu)
	var menuLanguage string
	var trayMode string
	updateTray := func() {
		backend.mu.Lock()
		running := backend.core != nil
		mode := ""
		if running {
			mode = backend.core.mode
			if mode == "" {
				mode = "running"
			}
		}
		language := backend.prefs.Language
		backend.mu.Unlock()
		if language == "system" {
			languages, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
			if len(languages) > 0 {
				language = languages[0]
			}
		}
		translate := func(en, zh string) string {
			if strings.HasPrefix(strings.ToLower(language), "zh") {
				return zh
			}
			return en
		}
		if language != menuLanguage {
			start.SetLabel(translate("Start", "启动"))
			stop.SetLabel(translate("Stop", "停止"))
			restart.SetLabel(translate("Restart", "重启"))
			exit.SetLabel(translate("Exit", "退出"))
			menu.Update()
			menuLanguage = language
		}
		label := "Sing Man · " + translate("Stopped", "已停止")
		if running {
			label = "Sing Man · " + translate("Running", "运行中")
			switch mode {
			case "proxy":
				label += " · " + translate("System proxy", "系统代理")
			case "tun":
				label += " · " + translate("TUN", "虚拟网卡")
			case "mixed":
				label += " · " + translate("Dual", "组合模式")
			}
		}
		if mode != trayMode {
			tray.SetIcon(trayModeIcon(mode))
			trayMode = mode
		}
		tray.SetTooltip(label)
	}
	updateTray()
	backend.refreshTray = func() { application.InvokeAsync(updateTray) }
	stopMonitor, err := monitorWindow(instance, attributes, show, backend.quit)
	if err != nil {
		log.Fatal(err)
	}
	defer stopMonitor()
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if !autostart {
			show()
		}
		if startElevated {
			trayAction("start")(nil)
		} else {
			go func() {
				backend.startAtLogin()
				backend.checkAppInBackground()
			}()
		}
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
