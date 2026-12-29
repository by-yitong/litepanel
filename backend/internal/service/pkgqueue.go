package service

// 全局包管理器互斥队列:apt/dnf/yum/apk 同一时刻只允许一个安装任务在跑,
// 后到任务排队等待(FIFO)而不是撞 dpkg/rpm 锁直接失败。
// 所有走系统包管理器的安装路径(系统软件商店、Nginx、Docker、PHP 源码编译
// 工具链、PHP 扩展系统依赖)都必须先 AcquirePkg 再执行包管理命令。

import (
	"context"
	"errors"
	"strings"
	"sync"

	"litepanel/internal/model"
)

// pkgLockReadableMsg 包管理器锁被外部进程占用时的可读错误文案(任务 error 用;
// 原始英文输出仍保留在任务日志里)。
const pkgLockReadableMsg = "有其他软件安装进程占用包管理器,请稍后重试"

// aptLockTimeoutArg apt 系锁等待:外部 apt 占用 dpkg 锁时最多等 600 秒再失败。
const aptLockTimeoutArg = "DPkg::Lock::Timeout=600"

// withPkgLockWait 给包管理器命令加锁等待参数(兜底面板之外的 apt/apk 进程占用):
//   - apt-get/apt:-o DPkg::Lock::Timeout=600
//   - apk:--wait 600(apk-tools 全局选项,等数据库锁)
//   - dnf/yum/microdnf:无等价的锁超时选项,dnf 自身会等待 rpm 锁,不加参数。
func withPkgLockWait(name string, args []string) []string {
	switch name {
	case "apt-get", "apt":
		for _, a := range args {
			if a == aptLockTimeoutArg {
				return args
			}
		}
		return append([]string{"-o", aptLockTimeoutArg}, args...)
	case "apk":
		for _, a := range args {
			if a == "--wait" {
				return args
			}
		}
		return append([]string{"--wait", "600"}, args...)
	default:
		return args
	}
}

// isPkgLockErrorText 判断命令输出/错误文本是否为包管理器锁冲突。
func isPkgLockErrorText(s string) bool {
	s = strings.ToLower(s)
	for _, pat := range []string{
		"could not get lock",               // apt:Could not get lock /var/lib/dpkg/lock-frontend
		"unable to lock",                   // apt/apk:Unable to lock directory / database
		"lock-frontend",                    // dpkg 前端锁
		"dpkg lock",                        // dpkg lock 相关
		"waiting for cache lock",           // apt 缓存锁等待超时
		"another app is currently holding", // yum/dnf 锁
		"can't create transaction lock",    // rpm 事务锁
		"cannot create transaction lock",
		"failed to obtain lock",            // dnf/rpm
		"resource temporarily unavailable", // apk 锁(EAGAIN),仅在包管理命令输出中判定
	} {
		if strings.Contains(s, pat) {
			return true
		}
	}
	return false
}

// pkgLockReadableError 若 output/err 命中包管理器锁冲突,返回可读中文错误;
// 否则原样返回 err。原始输出应已写入任务日志,不在此重复携带。
func pkgLockReadableError(err error, output string) error {
	if err == nil {
		return nil
	}
	if isPkgLockErrorText(output) || isPkgLockErrorText(err.Error()) {
		return errors.New(pkgLockReadableMsg)
	}
	return err
}

// tailBuffer 只保留尾部 N 字节的写入器:包管理命令输出已流式进任务日志,
// 这里留一份尾巴用于失败时判定锁冲突并翻译错误文案。
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	cap int
}

func newTailBuffer(capacity int) *tailBuffer { return &tailBuffer{cap: capacity} }

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.cap {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.cap:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// PkgQueue 进程内 FIFO 互斥队列。holder 为当前持有者的 taskID(0=空闲),
// 同一任务重复 Acquire 按引用计数放行,避免嵌套调用自死锁。
type PkgQueue struct {
	mu      sync.Mutex
	holder  uint64 // 持有者键:taskID 非 0 时即 taskID,为 0 时用内部序号
	refs    int
	seq     uint64
	waiters []*pkgWaiter
}

type pkgWaiter struct {
	key uint64
	ch  chan struct{}
}

// globalPkgQueue 全进程单例:即便存在多个 TaskManager 实例也共用同一把锁。
var globalPkgQueue = &PkgQueue{}

// Acquire 排队获取包管理器使用权。需要等待时先回调 onWait(ahead=前面任务数);
// ctx 取消时从队列移除并返回 ctx.Err()。返回的 release 幂等。
func (q *PkgQueue) Acquire(ctx context.Context, taskID uint, onWait func(ahead int)) (func(), error) {
	q.mu.Lock()
	key := uint64(taskID)
	if key == 0 {
		q.seq++
		key = q.seq + (1 << 63) // 与真实 taskID 区分
	}
	if q.holder == 0 && len(q.waiters) == 0 {
		q.holder = key
		q.refs = 1
		q.mu.Unlock()
		return q.releaseOnce(key), nil
	}
	if taskID != 0 && q.holder == key {
		q.refs++
		q.mu.Unlock()
		return q.releaseOnce(key), nil
	}
	w := &pkgWaiter{key: key, ch: make(chan struct{})}
	ahead := len(q.waiters)
	if q.holder != 0 {
		ahead++
	}
	q.waiters = append(q.waiters, w)
	q.mu.Unlock()

	if onWait != nil {
		onWait(ahead)
	}
	select {
	case <-w.ch:
		return q.releaseOnce(key), nil
	case <-ctx.Done():
		q.mu.Lock()
		removed := false
		for i, x := range q.waiters {
			if x == w {
				q.waiters = append(q.waiters[:i], q.waiters[i+1:]...)
				removed = true
				break
			}
		}
		granted := !removed && q.holder == key
		q.mu.Unlock()
		if granted {
			// 取消与授予同时发生:归还使用权再返回取消
			q.release(key)
		}
		return nil, ctx.Err()
	}
}

func (q *PkgQueue) releaseOnce(key uint64) func() {
	var once sync.Once
	return func() { once.Do(func() { q.release(key) }) }
}

func (q *PkgQueue) release(key uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.holder != key {
		return
	}
	q.refs--
	if q.refs > 0 {
		return
	}
	q.holder = 0
	if len(q.waiters) > 0 {
		next := q.waiters[0]
		q.waiters = q.waiters[1:]
		q.holder = next.key
		q.refs = 1
		close(next.ch)
	}
}

// Waiting 返回当前排队等待的任务数(不含正在执行的持有者)。
func (q *PkgQueue) Waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.waiters)
}

// AcquirePkg 任务内获取包管理器使用权:排队期间任务状态置 queued 并写日志
// 「排队中(前面还有 N 个)」,拿到后恢复 running。调用方 defer release()。
func (tm *TaskManager) AcquirePkg(ctx context.Context, taskID uint, log *TaskLogger) (func(), error) {
	waited := false
	release, err := globalPkgQueue.Acquire(ctx, taskID, func(ahead int) {
		waited = true
		if log != nil {
			log.Logf("排队中(前面还有 %d 个软件安装任务),等待包管理器空闲…", ahead)
		}
		tm.setTaskStatus(taskID, model.TaskStatusQueued)
	})
	if err != nil {
		return nil, err
	}
	if waited {
		tm.setTaskStatus(taskID, model.TaskStatusRunning)
		if log != nil {
			log.Logf("包管理器已空闲,开始安装…")
		}
	}
	return release, nil
}

func (tm *TaskManager) setTaskStatus(taskID uint, status string) {
	if tm == nil || tm.db == nil || taskID == 0 {
		return
	}
	tm.db.Model(&model.Task{}).Where("id = ?", taskID).Update("status", status)
}
