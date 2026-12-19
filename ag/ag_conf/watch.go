package ag_conf

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/aif-go/ag-core/ag/ag_crypto"
)

// Deprecated: use container-managed *WatcherManager via NewWatcherManagerInstance.
var WatcherM *WatcherManager

// var global_watcherChan = make(chan Watcher, 512) // TODO 评估该缓存方式的可行性

type ConfigChangeListener func(k, v string)
type ChangePropertySources func(propertySources []IPropertySource)

// RegisterWatcher 注册watcher
// Deprecated: use (*WatcherManager).RegisterWatcher on the injected instance.
func RegisterWatcher(w Watcher) {
	WatcherM.watcherChan <- w
}

func init() {
	WatcherM = &WatcherManager{
		refreshMap:     make(map[string][]func(k, v string)),
		refreshChan:    make(chan []IPropertySource, 50),
		watcherChan:    make(chan Watcher, 512),
		watchers:       make([]Watcher, 0),
		refreshMapLock: sync.RWMutex{},
		watchersLock:   sync.RWMutex{},
	}
}

type Watcher interface {
	// Start(context.Context, chan []IPropertySource)
	Start(context.Context, ChangePropertySources)
	Stop()
}

type WatcherManager struct {
	ctx    context.Context
	cancel context.CancelFunc

	env         IConfigurableEnvironment
	refreshMap  map[string][]func(k, v string)
	refreshChan chan []IPropertySource
	watcherChan chan Watcher

	watchers []Watcher

	refreshMapLock sync.RWMutex
	watchersLock   sync.RWMutex
	closeOnce      sync.Once

	decryptOpts DecryptOptions
	readyed     bool
}

// NewWatcherManagerInstance 创建独立的 WatcherManager 实例，不写入包级全局变量。
func NewWatcherManagerInstance(env IConfigurableEnvironment) *WatcherManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &WatcherManager{
		ctx:            ctx,
		cancel:         cancel,
		env:            env,
		refreshMap:     make(map[string][]func(k, v string)),
		refreshChan:    make(chan []IPropertySource, 50),
		watcherChan:    make(chan Watcher, 512),
		watchers:       make([]Watcher, 0),
		refreshMapLock: sync.RWMutex{},
		watchersLock:   sync.RWMutex{},
		decryptOpts:    DecryptOptions{Registry: ag_crypto.DefaultRegistry()},
		readyed:        true,
	}
}

// SetDecryptOptions 配置运行期热刷新时使用的解密注册表与严格模式选项。
func (wm *WatcherManager) SetDecryptOptions(opts DecryptOptions) {
	wm.watchersLock.Lock()
	defer wm.watchersLock.Unlock()
	wm.decryptOpts = opts
}

// Run 启动 WatcherManager 事件循环。
func (wm *WatcherManager) Run(ctx context.Context) error {
	return wm.run(ctx)
}

// Close 关闭 WatcherManager 及所有已注册的 Watcher。
func (wm *WatcherManager) Close() {
	wm.close()
}

// NotifyChange 将配置中心推送的新属性源送入热刷新队列。
func (wm *WatcherManager) NotifyChange(propertySources []IPropertySource) {
	if len(propertySources) == 0 {
		return
	}
	wm.changePropertySources(propertySources)
}

// NewConfigWatcherManager 初始化并返回全局 WatcherManager（过渡兼容入口）。
// Deprecated: use NewWatcherManagerInstance.
func NewConfigWatcherManager(env IConfigurableEnvironment) *WatcherManager {
	ctx, cancel := context.WithCancel(context.Background())
	WatcherM.ctx = ctx
	WatcherM.cancel = cancel
	WatcherM.env = env
	WatcherM.readyed = true
	return WatcherM
}

func (wm *WatcherManager) RegChangeListener(key string, listener ConfigChangeListener) {
	wm.refreshMapLock.Lock()
	defer wm.refreshMapLock.Unlock()

	if _, ok := wm.refreshMap[key]; !ok {
		wm.refreshMap[key] = make([]func(k, v string), 0)
	}
	wm.refreshMap[key] = append(wm.refreshMap[key], listener)
}

func (wm *WatcherManager) RegisterWatcher(w Watcher) {
	wm.watcherChan <- w
}

func (wm *WatcherManager) run(ctx context.Context) error {
	if !wm.readyed {
		return fmt.Errorf("watcherManager not ready")
	}

	defer func() {
		slog.Info("watcherManager run stoped")
	}()

	for {
		select {
		case watcher := <-wm.watcherChan:
			// 增加watcher
			wm.startWatcher(watcher)
		case propertySources := <-wm.refreshChan:
			// 参数刷新
			wm.refreshPropertySources(propertySources)
		// watcherManager超时轮询，用于watcher自检
		case <-time.After(60 * time.Second):
			// TODO 自检
			// slog.Info("watcherManager check")
		case <-wm.ctx.Done():
			slog.Info("watcherManager ctx done")
			return nil
		case <-ctx.Done(): // 外部ctx关闭，关闭watcherManager
			slog.Info("parent ctx done")
			wm.close()
			return nil
		}
	}
}

func (wm *WatcherManager) close() {
	wm.closeOnce.Do(func() {
		slog.Info("watcherManager close")

		wm.watchersLock.Lock()
		defer func() {
			wm.cancel()
			wm.watchersLock.Unlock()
		}()

		for _, watcher := range wm.watchers {
			slog.Info(fmt.Sprintf("stop watcher %T", watcher))
			watcher.Stop()
		}
	})
}

func (wm *WatcherManager) startWatcher(w Watcher) {
	wm.watchersLock.Lock()
	defer wm.watchersLock.Unlock()
	defer func() {
		if r := recover(); r != nil {
			slog.Error(fmt.Sprintf("startWatcher recover err:%v", r))
		}
	}()

	// 如果wm已关闭，不启动watcher
	if wm.ctx.Err() != nil {
		return
	}

	wm.watchers = append(wm.watchers, w)
	go func() {
		// 启动watcher
		w.Start(wm.ctx, wm.changePropertySources)
	}()
}

func (wm *WatcherManager) changePropertySources(propertySources []IPropertySource) {
	wm.refreshChan <- propertySources
}

type WatcherServer struct {
	wm *WatcherManager
}

func NewWatcherServer(wm *WatcherManager) *WatcherServer {
	return &WatcherServer{
		wm: wm,
	}
}

func (ws *WatcherServer) Start(ctx context.Context) error {
	return ws.wm.run(ctx)
}

func (ws *WatcherServer) Stop(ctx context.Context) error {
	ws.wm.close()
	return nil
}
