package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"litepanel/internal/model"
)

// TestPkgQueueSerialFIFO 队列串行:FIFO 顺序、排队计数、同一时刻只有一个持有者。
func TestPkgQueueSerialFIFO(t *testing.T) {
	q := &PkgQueue{}
	ctx := context.Background()
	release1, err := q.Acquire(ctx, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var order []uint
	ahead := map[uint]int{}
	var wg sync.WaitGroup
	for _, id := range []uint{2, 3} {
		wg.Add(1)
		go func(id uint) {
			defer wg.Done()
			release, err := q.Acquire(ctx, id, func(n int) {
				mu.Lock()
				ahead[id] = n
				mu.Unlock()
			})
			if err != nil {
				t.Errorf("Acquire %d: %v", id, err)
				return
			}
			mu.Lock()
			order = append(order, id)
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			release()
		}(id)
		// 保证入队顺序确定:等该 waiter 真正排进队列再起下一个
		deadline := time.Now().Add(2 * time.Second)
		for q.Waiting() < int(id-1) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	}
	if got := q.Waiting(); got != 2 {
		t.Fatalf("应有 2 个排队,实际 %d", got)
	}
	release1()
	wg.Wait()
	if !reflect.DeepEqual(order, []uint{2, 3}) {
		t.Fatalf("应 FIFO 串行执行 [2 3],实际 %v", order)
	}
	if ahead[2] != 1 || ahead[3] != 2 {
		t.Fatalf("排队计数不符: %v", ahead)
	}
	// 全部释放后可立即再获取
	release, err := q.Acquire(ctx, 9, nil)
	if err != nil {
		t.Fatal(err)
	}
	release()
	release() // 幂等
}

// TestPkgQueueCancelWhileQueued 排队中取消:从队列移除,不阻塞后面任务。
func TestPkgQueueCancelWhileQueued(t *testing.T) {
	q := &PkgQueue{}
	release1, _ := q.Acquire(context.Background(), 1, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := q.Acquire(ctx, 2, nil)
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for q.Waiting() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("排队取消应返回 context.Canceled,实际 %v", err)
	}
	if q.Waiting() != 0 {
		t.Fatalf("取消后队列应为空,实际 %d", q.Waiting())
	}
	release1()
	release3, err := q.Acquire(context.Background(), 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	release3()
}

// TestPkgQueueReentrant 同一任务嵌套 Acquire 不自死锁,引用计数释放。
func TestPkgQueueReentrant(t *testing.T) {
	q := &PkgQueue{}
	ctx := context.Background()
	r1, _ := q.Acquire(ctx, 7, nil)
	r2, err := q.Acquire(ctx, 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	r2()
	// 仍持有:他人应排队
	acquired := make(chan func(), 1)
	go func() {
		r, _ := q.Acquire(ctx, 8, nil)
		acquired <- r
	}()
	select {
	case <-acquired:
		t.Fatal("引用未全释放时他人不应拿到队列")
	case <-time.After(50 * time.Millisecond):
	}
	r1()
	select {
	case r := <-acquired:
		r()
	case <-time.After(2 * time.Second):
		t.Fatal("释放后排队任务应被授予")
	}
}

// TestWithPkgLockWait apt/apk 加锁等待参数,dnf 不加,重复调用不叠加。
func TestWithPkgLockWait(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{"apt-get", []string{"install", "-y", "nginx"}, []string{"-o", aptLockTimeoutArg, "install", "-y", "nginx"}},
		{"apt", []string{"update"}, []string{"-o", aptLockTimeoutArg, "update"}},
		{"apk", []string{"add", "--no-cache", "nginx"}, []string{"--wait", "600", "add", "--no-cache", "nginx"}},
		{"dnf", []string{"install", "-y", "nginx"}, []string{"install", "-y", "nginx"}},
		{"yum", []string{"install", "-y", "nginx"}, []string{"install", "-y", "nginx"}},
		{"systemctl", []string{"enable", "--now", "nginx"}, []string{"enable", "--now", "nginx"}},
	}
	for _, c := range cases {
		if got := withPkgLockWait(c.name, c.args); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v: got %v want %v", c.name, c.args, got, c.want)
		}
		// 幂等:再套一层不变
		once := withPkgLockWait(c.name, c.args)
		if got := withPkgLockWait(c.name, once); !reflect.DeepEqual(got, once) {
			t.Errorf("%s 重复注入: %v -> %v", c.name, once, got)
		}
	}
}

// TestPkgLockReadableError dpkg 锁原始报错翻译成可读中文,其他错误原样保留。
func TestPkgLockReadableError(t *testing.T) {
	raw := "E: Could not get lock /var/lib/dpkg/lock-frontend. It is held by process 12877 (apt-get)\n" +
		"E: Unable to acquire the dpkg frontend lock (/var/lib/dpkg/lock-frontend), is another process using it?"
	err := pkgLockReadableError(errors.New("exit status 100"), raw)
	if err == nil || err.Error() != pkgLockReadableMsg {
		t.Fatalf("锁冲突应翻译为可读文案,实际 %v", err)
	}
	if strings.Contains(err.Error(), "Could not get lock") {
		t.Fatal("任务错误不应携带原始英文锁报错")
	}
	other := errors.New("安装软件包 foo 失败: Unable to locate package foo")
	if got := pkgLockReadableError(other, "E: Unable to locate package foo"); got != other {
		t.Fatalf("非锁错误应原样返回,实际 %v", got)
	}
	if pkgLockReadableError(nil, raw) != nil {
		t.Fatal("nil 错误应保持 nil")
	}
}

// TestCreateForDedup 同类进行中任务防重:第二次返回已有任务;结束后可新建。
func TestCreateForDedup(t *testing.T) {
	tm := newTestTaskManager(t)
	first, existed, err := tm.CreateForDedup(nil, model.TaskTypeComponentInstall, "安装 Nginx", "component", nil)
	if err != nil || existed {
		t.Fatalf("首次创建: existed=%v err=%v", existed, err)
	}
	second, existed, err := tm.CreateForDedup(nil, model.TaskTypeComponentInstall, "安装 Nginx", "component", nil)
	if err != nil || !existed || second.ID != first.ID {
		t.Fatalf("重复创建应返回已有任务 %d: got %+v existed=%v err=%v", first.ID, second, existed, err)
	}
	// 不同名不防重
	other, existed, err := tm.CreateForDedup(nil, model.TaskTypeComponentInstall, "安装 Docker", "component", nil)
	if err != nil || existed || other.ID == first.ID {
		t.Fatalf("不同组件不应防重: %+v existed=%v err=%v", other, existed, err)
	}
	// 终态后可新建
	tm.db.Model(&model.Task{}).Where("id = ?", first.ID).Update("status", model.TaskStatusSuccess)
	third, existed, err := tm.CreateForDedup(nil, model.TaskTypeComponentInstall, "安装 Nginx", "component", nil)
	if err != nil || existed || third.ID == first.ID {
		t.Fatalf("终态后应新建: %+v existed=%v err=%v", third, existed, err)
	}
}

// TestAcquirePkgQueuedStatus 排队期间任务状态 queued + 日志排队文案,拿到后恢复 running。
func TestAcquirePkgQueuedStatus(t *testing.T) {
	tm := newTestTaskManager(t)
	blocker, _ := tm.Create(model.TaskTypeSysAppInstall, "安装系统软件 A", "sysapp", nil)
	waiter, _ := tm.Create(model.TaskTypeSysAppInstall, "安装系统软件 B", "sysapp", nil)

	started := make(chan struct{})
	unblock := make(chan struct{})
	tm.Run(blocker, func(ctx context.Context, log *TaskLogger) error {
		release, err := tm.AcquirePkg(ctx, blocker.ID, log)
		if err != nil {
			return err
		}
		defer release()
		close(started)
		<-unblock
		return nil
	})
	<-started
	tm.Run(waiter, func(ctx context.Context, log *TaskLogger) error {
		release, err := tm.AcquirePkg(ctx, waiter.ID, log)
		if err != nil {
			return err
		}
		defer release()
		return nil
	})
	// 等 waiter 进入 queued
	deadline := time.Now().Add(5 * time.Second)
	for {
		task, _ := tm.Get(waiter.ID)
		if task.Status == model.TaskStatusQueued {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiter 应进入 queued,实际 %s", task.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(unblock)
	waitTaskStatus(t, tm, blocker.ID, model.TaskStatusSuccess)
	waitTaskStatus(t, tm, waiter.ID, model.TaskStatusSuccess)
}

// TestSysInstallDedupReturnsExisting 系统软件重复点击安装返回已有任务,不重复入队。
func TestSysInstallDedupReturnsExisting(t *testing.T) {
	ctx := context.Background()
	fake := &sysFakeExec{}
	svc := newTestSysStore(t, "apt-get", fake)
	rec := &model.SysApp{AppID: "mysql", Name: "MySQL", Status: model.SysAppStatusInstalling}
	if err := svc.DB.Create(rec).Error; err != nil {
		t.Fatal(err)
	}
	existing, err := svc.Tasks.CreateFor(sysTestViewer, model.TaskTypeSysAppInstall, "安装系统软件 MySQL", "sysapp", &rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, task, err := svc.Install(ctx, sysTestViewer, SysInstallInput{AppID: "mysql"})
	if err != nil {
		t.Fatalf("重复安装不应报错: %v", err)
	}
	if task == nil || task.ID != existing.ID {
		t.Fatalf("应返回已有任务 %d,实际 %+v", existing.ID, task)
	}
	var count int64
	svc.DB.Model(&model.Task{}).Where("type = ?", model.TaskTypeSysAppInstall).Count(&count)
	if count != 1 {
		t.Fatalf("不应新建任务,任务数 %d", count)
	}
}
