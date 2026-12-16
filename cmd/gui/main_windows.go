package main

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/Leovikii/sing-man/internal/configuration"
	"github.com/Leovikii/sing-man/ui"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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
			restoreErr := backend.restoreProxy()
			if restoreErr != nil && !errors.Is(restoreErr, errSavedProxy) {
				log.Fatal(restoreErr)
			}
			if err := removeUserData(backend.dir); err != nil {
				log.Fatal(err)
			}
			if restoreErr != nil {
				os.Exit(2)
			}
		}
		return
	}
	status, err := windows.WaitForSingleObject(lock, 0)
	if err != nil || (status != windows.WAIT_OBJECT_0 && status != windows.WAIT_ABANDONED) {
		signalWindow(instance, "show")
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
	if len(os.Args) == 2 && os.Args[1] == "--update-failed" {
		backend.updates["app"] = map[string]any{"state": "installError", "error": "Update failed"}
	}
	if err := backend.restoreProxy(); err != nil {
		backend.status = "recoveryFailed"
	}
	stopSessionWindow, err := watchSessionEnd(func() {
		backend.cancel()
		if err := backend.endSession(); err != nil {
			log.Printf("restore system proxy at session end: %v", err)
		}
		go func() {
			backend.mu.Lock()
			client := backend.service
			backend.mu.Unlock()
			if client != nil {
				client.Close()
			}
		}()
	}, backend.suspendAutomaticConnection, backend.resumeAutomaticConnection)
	if err != nil {
		log.Fatal(err)
	}
	defer stopSessionWindow()
	if err := backend.startDashboardHost(); err != nil {
		log.Fatal(err)
	}
	assets, err := fs.Sub(bundle, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	windowOptions := application.WindowsOptions{
		WebviewUserDataPath:           filepath.Join(backend.dir, "webview"),
		DisableQuitOnLastWindowClosed: true,
		AdditionalBrowserArgs:         []string{"--disable-pinch"},
	}
	if browserTestArg != "" {
		windowOptions.AdditionalBrowserArgs = append(windowOptions.AdditionalBrowserArgs, browserTestArg)
	}
	app := application.New(application.Options{
		Name:       "Sing Man",
		Icon:       trayIcon,
		Assets:     application.AssetOptions{Handler: ui.CompressedAssets(assets, application.BundledAssetFileServer(assets))},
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
			if quitting.Load() || backend.resetData.Load() {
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
				backend.setDashboardVisible(true)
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
			for _, change := range []struct {
				event   events.WindowEventType
				visible bool
			}{
				{events.Windows.WindowMinimise, false}, {events.Windows.WindowUnMinimise, true},
				{events.Windows.WindowHide, false}, {events.Windows.WindowShow, true},
			} {
				window.OnWindowEvent(change.event, func(*application.WindowEvent) {
					if backend.window.Load() == window {
						backend.setDashboardVisible(change.visible)
					}
				})
			}
			window.OnWindowEvent(events.Common.WindowRuntimeReady, func(event *application.WindowEvent) {
				if backend.window.Load() == window {
					backend.setDashboardVisible(!window.IsMinimised())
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
					backend.traySequence++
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
	requestExit := func() {
		if backend.window.Load() == nil || backend.windowClosing.Load() {
			backend.quit()
			return
		}
		show()
		app.Event.Emit("sing-man:quit-request")
	}
	exit := menu.Add("Exit").OnClick(func(*application.Context) { requestExit() })
	tray.SetMenu(menu)
	var menuLanguage string
	var trayMode string
	trayTooltip := "Sing Man"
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
		label := "Sing Man - " + translate("Stopped", "已停止")
		if running {
			label = "Sing Man - " + translate("Running", "运行中")
		}
		if mode != trayMode {
			tray.SetIcon(trayModeIcon(mode))
			trayMode = mode
		}
		if label != trayTooltip {
			tray.SetTooltip(label)
			trayTooltip = label
		}
	}
	updateTray()
	backend.refreshTray = func() { application.InvokeAsync(updateTray) }
	stopMonitor, err := monitorWindow(instance, attributes, show, requestExit)
	if err != nil {
		log.Fatal(err)
	}
	defer stopMonitor()
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if !autostart {
			show()
		}
		backend.startAutomaticConnection(true)
		go backend.checkAppInBackground()
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
	if backend.resetData.Load() {
		// WebView2 writes its final profile files after the window closes.
		waitForWebView()
		if err := retryRemoval(func() error { return configuration.EmptyDirectory(backend.dir) }); err != nil {
			message, _ := windows.UTF16PtrFromString(err.Error())
			title, _ := windows.UTF16PtrFromString("Sing Man")
			windows.MessageBox(0, message, title, windows.MB_ICONERROR)
		}
	}
}

// Start identifies desktop apps by a known folder and a relative executable path.
func removeStartTile() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFilesX64, windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86} {
		base, err := windows.KnownFolderPath(id, 0)
		if err != nil || !strings.EqualFold(filepath.Dir(exe), filepath.Join(base, "Sing Man")) {
			continue
		}
		root := `Software\Microsoft\Windows\CurrentVersion\Start\TileProperties\W~` + windows.GUID(*id).String()
		if err := removeTileEntry(filepath.Join(root, "Sing Man"), filepath.Base(exe)); err != nil {
			return err
		}
	}
	return nil
}

func removeTileEntry(startTile, exe string) error {
	if err := registry.DeleteKey(registry.CURRENT_USER, filepath.Join(startTile, exe)); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, startTile, registry.READ)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	info, err := key.Stat()
	key.Close()
	if err != nil || info.SubKeyCount != 0 || info.ValueCount != 0 {
		return err
	}
	return registry.DeleteKey(registry.CURRENT_USER, startTile)
}

func waitForWebView() {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ParentProcessID != uint32(os.Getpid()) || !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "msedgewebview2.exe") {
			continue
		}
		proc, err := windows.OpenProcess(windows.SYNCHRONIZE, false, entry.ProcessID)
		if err == nil {
			windows.WaitForSingleObject(proc, 5000)
			windows.CloseHandle(proc)
		}
	}
}

func (b *Backend) requestDataReset() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(b.dir, exe); err == nil && filepath.IsLocal(rel) {
		return errors.New("application is in the data directory")
	}
	if err := b.restoreProxy(); err != nil {
		return err
	}
	if autostartEnabled() {
		if err := setAutostart(false); err != nil {
			return err
		}
	}
	b.mu.Lock()
	b.autoStopped = true
	b.cancelAutomaticLocked()
	b.mu.Unlock()
	b.resetData.Store(true)
	b.closeToTray()
	return nil
}

func removeUserData(dir string) error {
	if err := removeStartTile(); err != nil {
		return err
	}
	for _, path := range []string{autoRunKey, `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`} {
		key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = key.DeleteValue("Sing Man")
		key.Close()
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return retryRemoval(func() error { return os.RemoveAll(dir) })
}

func retryRemoval(remove func() error) error {
	var err error
	for range 20 {
		if err = remove(); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}
