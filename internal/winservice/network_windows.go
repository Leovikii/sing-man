package winservice

import (
	"errors"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const watchRetries = 4

// WatchRetry schedules only failed registrations. No timer remains in steady state.
func WatchRetry(attempt int) <-chan time.Time {
	if attempt >= watchRetries {
		return nil
	}
	return time.After(time.Second << attempt)
}

type DefaultRoute struct {
	LUID    uint64
	gateway windows.RawSockaddrInet
}

func ReadDefaultRoutes() (map[DefaultRoute]struct{}, error) {
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	routes := make(map[DefaultRoute]struct{})
	for _, row := range table.Rows() {
		if row.DestinationPrefix.PrefixLength != 0 || row.Loopback != 0 {
			continue
		}
		link := windows.MibIfRow2{InterfaceLuid: row.InterfaceLuid}
		if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &link); err != nil {
			if errors.Is(err, windows.ERROR_NOT_FOUND) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
				continue
			}
			return nil, err
		}
		// The hardware bit excludes Wintun and other software tunnel adapters.
		if link.InterfaceAndOperStatusFlags&1 == 0 || link.OperStatus != windows.IfOperStatusUp {
			continue
		}
		routes[DefaultRoute{row.InterfaceLuid, row.NextHop}] = struct{}{}
	}
	return routes, nil
}

// Each process has one route watcher. Keep its channel outside native callback context.
var routeWake atomic.Pointer[chan struct{}]

func signalNetwork(wake *chan struct{}) {
	if wake != nil {
		select {
		case *wake <- struct{}{}:
		default:
		}
	}
}

var routeCallback = windows.NewCallback(func(_ uintptr, row *windows.MibIpForwardRow2, _ uint32) uintptr {
	if row == nil || row.DestinationPrefix.PrefixLength == 0 {
		signalNetwork(routeWake.Load())
	}
	return 0
})

var ipHelper = windows.NewLazySystemDLL("iphlpapi.dll")
var notifyInterfaces = ipHelper.NewProc("NotifyIpInterfaceChange")
var interfaceCallback = windows.NewCallback(func(_, _ uintptr, _ uint32) uintptr {
	signalNetwork(routeWake.Load())
	return 0
})

func WatchDefaultRoutes(wake chan struct{}) (func(), error) {
	if !routeWake.CompareAndSwap(nil, &wake) {
		return nil, errors.New("already watching default routes")
	}
	var routes, interfaces windows.Handle
	if err := windows.NotifyRouteChange2(windows.AF_UNSPEC, routeCallback, nil, false, &routes); err != nil {
		routeWake.Store(nil)
		return nil, err
	}
	if result, _, _ := notifyInterfaces.Call(windows.AF_UNSPEC, interfaceCallback, 0, 0, uintptr(unsafe.Pointer(&interfaces))); result != 0 {
		windows.CancelMibChangeNotify2(routes)
		routeWake.Store(nil)
		return nil, windows.Errno(result)
	}
	return func() {
		windows.CancelMibChangeNotify2(interfaces)
		windows.CancelMibChangeNotify2(routes)
		routeWake.Store(nil)
	}, nil
}

var connectivityWake atomic.Pointer[chan struct{}]
var notifyConnectivity = ipHelper.NewProc("NotifyNetworkConnectivityHintChange")
var getConnectivity = ipHelper.NewProc("GetNetworkConnectivityHint")

// Win64 passes the by-value connectivity hint through a pointer.
var connectivityCallback = windows.NewCallback(func(_, _ uintptr) uintptr {
	signalNetwork(connectivityWake.Load())
	return 0
})

func WatchConnectivity(wake chan struct{}) (func(), error) {
	if err := notifyConnectivity.Find(); err != nil {
		return nil, err
	}
	if !connectivityWake.CompareAndSwap(nil, &wake) {
		return nil, errors.New("already watching network connectivity")
	}
	var handle windows.Handle
	result, _, _ := notifyConnectivity.Call(connectivityCallback, 0, 0, uintptr(unsafe.Pointer(&handle)))
	if result != 0 {
		connectivityWake.Store(nil)
		return nil, windows.Errno(result)
	}
	return func() {
		windows.CancelMibChangeNotify2(handle)
		connectivityWake.Store(nil)
	}, nil
}

// Constrained Internet is the Windows hint for a network that requires sign-in.
// Use it only before a smart start, when the kernel has released its routes.
func HasCaptivePortal() bool {
	if err := getConnectivity.Find(); err != nil {
		return false
	}
	var hint struct {
		level uint32
		cost  uint32
		flags [4]byte
	}
	const constrainedInternet = 4
	result, _, _ := getConnectivity.Call(uintptr(unsafe.Pointer(&hint)))
	return result == 0 && hint.level == constrainedInternet
}
