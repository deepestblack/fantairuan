package protocol

import (
	"sync"

	"github.com/deepestblack/fantairuan/internal/tvmaxerr"
)

// State 是插件实例的握手状态（framework.md §10.5、§23.5）。
type State string

const (
	StateInitializing State = "initializing"
	StateReady        State = "ready"
	StateClosed       State = "closed"
	StateFailed       State = "failed"
)

// Session 维护单次插件进程握手的协议状态。
// 它不负责进程启动与 IO；supervisor 负责把 Conn 上的请求路由到这些方法。
type Session struct {
	mu sync.Mutex

	state       State
	hasVOD      bool
	hasLive     bool
	hasDanmaku  bool
	hasSubtitle bool
	hasCloudDrive bool
}

// NewSession 创建等待 system.initialize 的会话；业务流程由 manifest 声明决定。
func NewSession(hasVOD, hasLive, hasDanmaku, hasSubtitle, hasCloudDrive bool) *Session {
	return &Session{
		state:         StateInitializing,
		hasVOD:        hasVOD,
		hasLive:       hasLive,
		hasDanmaku:    hasDanmaku,
		hasSubtitle:   hasSubtitle,
		hasCloudDrive: hasCloudDrive,
	}
}

// State 返回当前状态。
func (s *Session) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// MarkReady 在 Host 收到合法 InitializeResult 后调用；initialize 返回即就绪。
func (s *Session) MarkReady() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateInitializing {
		return tvmaxerr.New(tvmaxerr.CodeProtocolMismatch, "只有 initializing 状态可以进入 ready")
	}
	s.state = StateReady
	return nil
}

// CheckBusinessMethod 校验 ready 状态与 manifest 声明的业务域。
func (s *Session) CheckBusinessMethod(method string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != StateReady {
		return tvmaxerr.New(tvmaxerr.CodePluginUnavailable, "插件尚未 ready，拒绝业务请求")
	}
	switch DomainOfMethod(method) {
	case DomainVOD:
		if !s.hasVOD {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "插件未提供点播方法组: "+method)
		}
	case DomainLive:
		if !s.hasLive {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "插件未提供直播方法组: "+method)
		}
	case DomainDanmaku:
		if !s.hasDanmaku {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "插件未提供弹幕方法组: "+method)
		}
	case DomainSubtitle:
		if !s.hasSubtitle {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "插件未提供字幕方法组: "+method)
		}
	case DomainCloudDrive:
		if !s.hasCloudDrive {
			return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "插件未提供云盘方法组: "+method)
		}
	default:
		return tvmaxerr.New(tvmaxerr.CodeInvalidArgument, "未知业务方法: "+method)
	}
	return nil
}

// Close 记录正常关闭；Fail 记录不可恢复错误。
func (s *Session) Close() {
	s.mu.Lock()
	s.state = StateClosed
	s.mu.Unlock()
}

func (s *Session) Fail() {
	s.mu.Lock()
	s.state = StateFailed
	s.mu.Unlock()
}
