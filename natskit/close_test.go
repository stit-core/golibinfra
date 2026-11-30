package natskit_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	"git.stit.tech/stit-core/golibinfra/logkit"
	"git.stit.tech/stit-core/golibinfra/natskit"
)

func TestConn_CloseWaitsForInflightHandler(t *testing.T) {
	url := natsURL(t)
	conn, err := natskit.NewConn(clientConfig(url), logkit.Nop())
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	bus := newBus(t, conn, logkit.Nop(), natskit.Config{})
	subject := subj(t, "slow")

	started := make(chan struct{}, 1)
	var finished atomic.Bool
	if _, err := bus.Subscribe(context.Background(), subject, func(context.Context, []byte) error {
		started <- struct{}{}
		time.Sleep(time.Second)
		finished.Store(true)
		return nil
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := bus.Publish(context.Background(), subject, []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	recv(t, started, 5*time.Second, "handler start")

	begin := time.Now()
	conn.Close()
	if !finished.Load() {
		t.Fatal("Close returned before the in-flight handler finished")
	}
	if elapsed := time.Since(begin); elapsed > 4*time.Second {
		t.Fatalf("Close took %v", elapsed)
	}
	if conn.Status() != natsgo.CLOSED {
		t.Fatalf("status after Close = %s, want CLOSED", conn.Status())
	}
	if _, err := bus.Subscribe(context.Background(), subj(t, "late"), func(context.Context, []byte) error { return nil }); !errors.Is(err, natskit.ErrClosed) {
		t.Fatalf("Subscribe after Close err = %v, want ErrClosed", err)
	}
}

func TestConn_CloseGivesUpAfterDrainTimeout(t *testing.T) {
	url := natsURL(t)
	log := &memLogger{}
	cfg := clientConfig(url)
	cfg.DrainTimeout = 300 * time.Millisecond
	conn, err := natskit.NewConn(cfg, log)
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	bus := newBus(t, conn, log, natskit.Config{})
	subject := subj(t, "stuck")

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	if _, err := bus.Subscribe(context.Background(), subject, func(context.Context, []byte) error {
		started <- struct{}{}
		<-release
		return nil
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := bus.Publish(context.Background(), subject, []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	recv(t, started, 5*time.Second, "handler start")

	begin := time.Now()
	conn.Close()
	close(release)
	if elapsed := time.Since(begin); elapsed > 3*time.Second {
		t.Fatalf("Close took %v, want ≈DrainTimeout", elapsed)
	}
	if conn.Status() != natsgo.CLOSED {
		t.Fatalf("status after Close = %s, want CLOSED", conn.Status())
	}
	if !log.has("warn", "natskit: drain timeout, handlers still in flight") {
		t.Fatalf("drain timeout not logged: %v", log.dump())
	}
}

// Обработчик, переживший бюджет drain, получает отмену ctx — кооперативная
// остановка вместо потери соединения без единого сигнала.
func TestConn_CloseCancelsHandlerContext(t *testing.T) {
	url := natsURL(t)
	cfg := clientConfig(url)
	cfg.DrainTimeout = 300 * time.Millisecond
	conn, err := natskit.NewConn(cfg, logkit.Nop())
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	bus := newBus(t, conn, logkit.Nop(), natskit.Config{})
	subject := subj(t, "cancelme")

	started := make(chan struct{}, 1)
	cancelled := make(chan error, 1)
	if _, err := bus.Subscribe(context.Background(), subject, func(hctx context.Context, _ []byte) error {
		started <- struct{}{}
		<-hctx.Done()
		cancelled <- hctx.Err()
		return hctx.Err()
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := bus.Publish(context.Background(), subject, []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	recv(t, started, 5*time.Second, "handler start")

	conn.Close()
	if err := recv(t, cancelled, 5*time.Second, "handler cancellation"); !errors.Is(err, context.Canceled) {
		t.Fatalf("handler ctx err = %v, want Canceled", err)
	}
}

// CloseContext укладывается в дедлайн ctx (fx StopTimeout), даже если
// DrainTimeout больше.
func TestConn_CloseContextHonoursDeadline(t *testing.T) {
	url := natsURL(t)
	cfg := clientConfig(url)
	cfg.DrainTimeout = 30 * time.Second
	conn, err := natskit.NewConn(cfg, logkit.Nop())
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	bus := newBus(t, conn, logkit.Nop(), natskit.Config{})
	subject := subj(t, "hang")

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	if _, err := bus.Subscribe(context.Background(), subject, func(context.Context, []byte) error {
		started <- struct{}{}
		<-release
		return nil
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := bus.Publish(context.Background(), subject, []byte("x")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	recv(t, started, 5*time.Second, "handler start")

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	begin := time.Now()
	conn.CloseContext(ctx)
	close(release)
	if elapsed := time.Since(begin); elapsed > 5*time.Second {
		t.Fatalf("CloseContext took %v, want ≈ctx deadline", elapsed)
	}
	if conn.Status() != natsgo.CLOSED {
		t.Fatalf("status after CloseContext = %s, want CLOSED", conn.Status())
	}
}

// Регрессия: горутина nats.Conn.Drain ставит DRAINING_PUBS, не проверяя, что соединение уже
// закрыто, и держит его до 5 секунд. Без остатка бюджета Close её не запускает.
func TestConn_CloseWithoutBudgetSkipsDrain(t *testing.T) {
	nc, err := natsgo.Connect(natsURL(t))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(nc.Close)
	log := &memLogger{}
	conn := natskit.ExportConnWith(nc, log, natskit.Config{DrainTimeout: 10 * time.Second})

	// Событие приходит из самого Drain: после Close оно уже в канале или его не будет.
	drained := nc.StatusChanged(natsgo.DRAINING_SUBS)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	conn.CloseContext(ctx)

	select {
	case <-drained:
		t.Error("Close without budget started nats.Conn.Drain: its goroutine races nc.Close")
	default:
	}
	if status := conn.Status(); status != natsgo.CLOSED {
		t.Errorf("status after CloseContext = %s, want CLOSED", status)
	}
	if !log.has("warn", "natskit: drain timeout, closing connection") {
		t.Errorf("forced close not logged: %v", log.dump())
	}
}

// Регрессия: Drain nats.go прерван — кончился бюджет или пропал сервер. Его горутина ставит уже
// закрытому соединению DRAINING_PUBS, а кит после Close отвечает «закрыто».
func TestConn_CloseStaysClosedAfterLateDrain(t *testing.T) {
	for name, interrupt := range map[string]func(context.CancelFunc, *blackholeProxy){
		"budget ran out": func(cancel context.CancelFunc, _ *blackholeProxy) { cancel() },
		"server gone":    func(_ context.CancelFunc, proxy *blackholeProxy) { proxy.disconnect() },
	} {
		t.Run(name, func(t *testing.T) {
			proxy := startBlackholeProxy(t, strings.TrimPrefix(natsURL(t), "nats://"))
			nc, err := natsgo.Connect("nats://" + proxy.addr())
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			t.Cleanup(nc.Close)
			conn := natskit.ExportConn(nc)

			// Зависший callback подписки мимо кита держит Drain, пока соединение не закрыто.
			subject := subj(t, "held")
			started, release := make(chan struct{}, 1), make(chan struct{})
			t.Cleanup(func() { close(release) })
			sub, err := nc.Subscribe(subject, func(*natsgo.Msg) {
				started <- struct{}{}
				<-release
			})
			if err != nil {
				t.Fatalf("subscribe: %v", err)
			}
			if err := nc.Publish(subject, []byte("x")); err != nil {
				t.Fatalf("publish: %v", err)
			}
			recv(t, started, 5*time.Second, "callback start")

			// Подписка в drain — его горутина уже проверила, что соединение открыто.
			draining := sub.StatusChanged(natsgo.SubscriptionDraining)
			flipped := nc.StatusChanged(natsgo.DRAINING_PUBS)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go func() {
				<-draining
				interrupt(cancel, proxy)
			}()
			conn.CloseContext(ctx)
			if status := conn.Status(); status != natsgo.CLOSED {
				t.Errorf("status right after CloseContext = %s, want CLOSED", status)
			}

			// nats.go, которая сверяет закрытие и перед сменой статуса, события не пришлёт.
			select {
			case <-flipped:
			case <-time.After(time.Second):
			}
			if status := conn.Status(); status != natsgo.CLOSED {
				t.Errorf("status after the late drain = %s, want CLOSED", status)
			}
			if err := conn.Healthy(); !errors.Is(err, natskit.ErrConnectionClosed) {
				t.Errorf("Healthy after the late drain = %v, want ErrConnectionClosed", err)
			}
		})
	}
}

// JetStream: Close ждёт обработчик, и его Ack успевает уйти до закрытия
// соединения — новый инстанс с тем же durable сообщение не получает.
func TestClient_CloseWaitsForJetStreamHandler(t *testing.T) {
	url := natsURL(t)
	stream := nameFor(t)
	subject := subj(t, "slow")
	cfg := clientConfig(url)
	cfg.JetStream = jsConfig(stream).JetStream
	cfg.JetStream.AckWait = 2 * time.Second
	cfg.JetStream.HandlerTimeout = 10 * time.Second

	client, err := natskit.New("t", cfg, logkit.Nop())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	started := make(chan struct{}, 1)
	var finished atomic.Bool
	if _, err := client.Stream().SubscribeStream(context.Background(), stream, subject, "slow",
		func(context.Context, []byte) error {
			started <- struct{}{}
			time.Sleep(time.Second)
			finished.Store(true)
			return nil
		}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := client.Stream().PublishStream(context.Background(), subject, []byte(`{}`)); err != nil {
		t.Fatalf("publish: %v", err)
	}
	recv(t, started, 10*time.Second, "handler start")

	client.Close()
	if !finished.Load() {
		t.Fatal("Close returned before the JetStream handler finished")
	}

	again, err := natskit.New("t", cfg, logkit.Nop())
	if err != nil {
		t.Fatalf("New (again): %v", err)
	}
	t.Cleanup(again.Close)
	redelivered := make(chan struct{}, 1)
	if _, err := again.Stream().SubscribeStream(context.Background(), stream, subject, "slow",
		func(context.Context, []byte) error {
			redelivered <- struct{}{}
			return nil
		}); err != nil {
		t.Fatalf("subscribe (again): %v", err)
	}
	expectSilence(t, redelivered, 4*time.Second, "redelivery of an acked message")
}

func TestConn_CloseIsIdempotentAndNilSafe(t *testing.T) {
	var nilConn *natskit.Conn
	nilConn.Close()
	nilConn.CloseContext(context.Background())

	conn, err := natskit.NewConn(clientConfig(natsURL(t)), logkit.Nop())
	if err != nil {
		t.Fatalf("NewConn: %v", err)
	}
	conn.Close()
	conn.Close()
	if err := conn.Healthy(); !errors.Is(err, natskit.ErrConnectionClosed) {
		t.Fatalf("Healthy after Close = %v, want ErrConnectionClosed", err)
	}
}
