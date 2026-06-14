package main

import (
	"fmt"
	"sync"
)

// ============================================================
// 1. 通用状态机内核 (对应 Java 的 BaseStatus/BaseEvent/StateMachine)
//    Go 的 struct 默认可比较,可以直接作为 map 的 key,
//    所以不需要像 Java 那样手写 equals/hashCode。
// ============================================================

// transition 是 "源状态 + 事件" 的组合键 (对应 StatusEventPair)
type transition[S comparable, E comparable] struct {
	source S
	event  E
}

// StateMachine 用一个 map 保存所有合法的状态流转:
//   (源状态, 事件) -> 目标状态
type StateMachine[S comparable, E comparable] struct {
	table map[transition[S, E]]S
}

func NewStateMachine[S comparable, E comparable]() *StateMachine[S, E] {
	return &StateMachine[S, E]{table: make(map[transition[S, E]]S)}
}

// Accept 声明一条流转规则: 指定源状态下,指定事件可推进到目标状态
func (m *StateMachine[S, E]) Accept(source S, event E, target S) {
	m.table[transition[S, E]{source, event}] = target
}

// GetTarget 根据 "当前状态 + 事件" 取目标状态;
// ok=false 表示这是一次非法推进 (没有定义对应规则)
func (m *StateMachine[S, E]) GetTarget(source S, event E) (target S, ok bool) {
	target, ok = m.table[transition[S, E]{source, event}]
	return
}

// ============================================================
// 2. 支付业务的状态与事件定义
//    注: 支付、退款等不同业务的状态机各自独立。
// ============================================================

type PaymentStatus string

const (
	StatusNone   PaymentStatus = ""        // 初始空状态 (单据创建前)
	StatusInit   PaymentStatus = "INIT"    // 初始化
	StatusPaying PaymentStatus = "PAYING"  // 支付中
	StatusPaid   PaymentStatus = "PAID"    // 支付成功 (终态)
	StatusFailed PaymentStatus = "FAILED"  // 支付失败 (终态)
)

type PaymentEvent string

const (
	EventCreate  PaymentEvent = "PAY_CREATE"  // 支付创建
	EventProcess PaymentEvent = "PAY_PROCESS" // 支付中
	EventSuccess PaymentEvent = "PAY_SUCCESS" // 支付成功
	EventFail    PaymentEvent = "PAY_FAIL"    // 支付失败
)

// 支付状态机: 全局初始化一次 (对应 Java 的 static 块)
var paymentSM = func() *StateMachine[PaymentStatus, PaymentEvent] {
	sm := NewStateMachine[PaymentStatus, PaymentEvent]()
	sm.Accept(StatusNone, EventCreate, StatusInit)    // 创建 -> 初始化
	sm.Accept(StatusInit, EventProcess, StatusPaying) // 初始化 -> 支付中
	sm.Accept(StatusPaying, EventSuccess, StatusPaid) // 支付中 -> 成功
	sm.Accept(StatusPaying, EventFail, StatusFailed)  // 支付中 -> 失败
	return sm
}()

// ============================================================
// 3. 支付单模型 + 按事件推进状态
// ============================================================

type StateMachineError struct {
	Current PaymentStatus
	Event   PaymentEvent
}

func (e *StateMachineError) Error() string {
	return fmt.Sprintf("状态转换失败: current=%s, event=%s", e.Current, e.Event)
}

type PaymentModel struct {
	mu            sync.Mutex // 单机并发保护;分布式还需 DB 行锁 + 版本号
	LastStatus    PaymentStatus
	CurrentStatus PaymentStatus
	Version       int64 // 乐观锁版本号,落库时配合 where version=? 使用
}

// TransferByEvent 根据事件推进状态 (对应 transferStatusByEvent)
func (p *PaymentModel) TransferByEvent(event PaymentEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	target, ok := paymentSM.GetTarget(p.CurrentStatus, event)
	if !ok {
		// 目标状态不存在 => 非法推进,抛出由调用方处理
		// 这正是状态机的价值: 比如 PAID 状态再来个 PAY_PROCESS 会被直接拦截,
		// 避免异步通知已置 PAID、同步返回又把单据推回 PAYING 的终态被改问题。
		return &StateMachineError{Current: p.CurrentStatus, Event: event}
	}
	p.LastStatus = p.CurrentStatus
	p.CurrentStatus = target
	p.Version++
	return nil
}

// ============================================================
// 4. 在支付业务代码中的使用 (对应 PaymentDomainServiceImpl.notify)
// ============================================================

func handleNotify(p *PaymentModel, event PaymentEvent) {
	if err := p.TransferByEvent(event); err != nil {
		var smErr *StateMachineError
		if e, ok := err.(*StateMachineError); ok {
			smErr = e
			fmt.Printf("  [非法推进,进入异常处理] %v\n", smErr)
		}
		return
	}
	// savePaymentModel(p)  // 落库: update ... set version=version+1 where id=? and version=?
	// ... 其它业务处理 (比如发消息)
	fmt.Printf("  推进成功: %s -> %s (version=%d)\n", p.LastStatus, p.CurrentStatus, p.Version)
}

func main() {
	p := &PaymentModel{CurrentStatus: StatusNone}

	fmt.Println("正常流程:")
	handleNotify(p, EventCreate)  // None  -> INIT
	handleNotify(p, EventProcess) // INIT  -> PAYING
	handleNotify(p, EventSuccess) // PAYING-> PAID

	fmt.Println("\n非法流程 (终态 PAID 再被推进, 状态机直接拦截):")
	handleNotify(p, EventProcess) // PAID + PAY_PROCESS 未定义 -> 报错
}
