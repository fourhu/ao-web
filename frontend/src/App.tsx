import { useEffect, useMemo, useRef, useState } from "react";
import { ApiError, buildSendPlan, type Session, type SessionHistoryTurn, type SendPlan, webBridge } from "./bridge";
import { classifySendFailure } from "./chat/sendPolicy";
import type { ChatLoginState } from "./chat/ChatLoginBand";
import { SessionChatSurfaceCore } from "./chat/SessionChatSurfaceCore";

type Project = { id: string; name: string };

type EventItem = { at: string; text: string };

function fmtTime(ts?: string) {
  if (!ts) return "-";
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return ts;
  return d.toLocaleString();
}

function statusText(session: Session | null) {
  if (!session) return "未选择";
  return session.displayStatus || session.status || "-";
}

export function App() {
  const [authed, setAuthed] = useState<boolean | null>(null);
  const [token, setToken] = useState("");
  const [loginErr, setLoginErr] = useState("");
  const [connErr, setConnErr] = useState("");

  const [projects, setProjects] = useState<Project[]>([]);
  const [projectId, setProjectId] = useState("");
  const [sessions, setSessions] = useState<Session[]>([]);
  const [sessionId, setSessionId] = useState("");
  const [turns, setTurns] = useState<SessionHistoryTurn[]>([]);

  const [message, setMessage] = useState("");
  const [sendState, setSendState] = useState("");
  const [sendErr, setSendErr] = useState("");
  const [sending, setSending] = useState(false);
  const [lastFailedMessage, setLastFailedMessage] = useState("");
  const [lastFailedDiscarded, setLastFailedDiscarded] = useState(false);
  const [loginBandState, setLoginBandState] = useState<ChatLoginState | null>(null);

  const [events, setEvents] = useState<EventItem[]>([]);
  const lastStatusRef = useRef("");
  const historyRef = useRef<HTMLDivElement | null>(null);
  const shouldStickToBottomRef = useRef(true);

  const selected = useMemo(() => sessions.find((s) => s.id === sessionId) || null, [sessions, sessionId]);

  function pushEvent(text: string) {
    setEvents((prev) => [{ at: new Date().toISOString(), text }, ...prev].slice(0, 60));
  }

  async function loadProjects() {
    const data = await webBridge.listProjects();
    const ps = data?.projects || [];
    setProjects(ps);
    if (!ps.length) {
      setProjectId("");
      return;
    }
    setProjectId((cur) => (cur && ps.some((p) => p.id === cur) ? cur : ps[0]!.id));
  }

  async function loadSessions(pid = projectId) {
    if (!pid) return;
    const data = await webBridge.listSessions(pid);
    const list = data?.sessions || [];
    setSessions(list);

    const cur = list.find((s) => s.id === sessionId) || null;
    if (!cur) {
      setSessionId("");
      setTurns([]);
      lastStatusRef.current = "";
      return;
    }

    const nowStatus = cur.displayStatus || cur.status || "";
    if (lastStatusRef.current && nowStatus && lastStatusRef.current !== nowStatus) {
      pushEvent(`状态变化: ${lastStatusRef.current} -> ${nowStatus}`);
    }
    lastStatusRef.current = nowStatus;
  }

  async function loadHistory(sid = sessionId) {
    if (!sid) return;
    const data = await webBridge.getSessionHistory(sid, 20);
    setTurns(data?.turns || []);
  }

  async function refreshAll(pid = projectId, sid = sessionId) {
    await loadProjects();
    await loadSessions(pid);
    if (sid) await loadHistory(sid);
  }

  useEffect(() => {
    void webBridge.checkAuth().then(setAuthed);
  }, []);

  useEffect(() => {
    if (!authed) return;
    void refreshAll();
    const timer = setInterval(() => {
      void loadSessions().then(() => {
        if (sessionId) {
          return loadHistory().then(() => pushEvent("轮询刷新成功"));
        }
      }).catch((e: any) => {
        setConnErr(e?.message || String(e));
      });
    }, 1500);
    return () => clearInterval(timer);
  }, [authed, projectId, sessionId]);

  function scrollHistoryToBottom() {
    const el = historyRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
  }

  function captureHistoryAnchor() {
    const el = historyRef.current;
    if (!el) return undefined;
    const fromBottom = el.scrollHeight - el.scrollTop;
    const delta = el.scrollHeight - (el.scrollTop + el.clientHeight);
    shouldStickToBottomRef.current = delta < 28;
    return { fromBottom };
  }

  function restoreHistoryAnchor(snapshot: { fromBottom: number }) {
    const el = historyRef.current;
    if (!el) return;
    if (shouldStickToBottomRef.current) {
      el.scrollTop = el.scrollHeight;
      return;
    }
    el.scrollTop = Math.max(0, el.scrollHeight - snapshot.fromBottom);
  }

  async function onLogin() {
    setLoginErr("");
    if (!token.trim()) {
      setLoginErr("请输入 token");
      return;
    }
    try {
      await webBridge.login(token.trim());
      setToken("");
      setAuthed(true);
      setLoginBandState(null);
      await refreshAll();
    } catch (e: any) {
      setLoginErr(e?.message || String(e));
    }
  }

  async function onSelectSession(id: string) {
    setSessionId(id);
    setEvents([]);
    setSendErr("");
    setLoginBandState(null);
    pushEvent("会话已切换，开始跟踪实时活动");
    await loadHistory(id);
  }

  async function onSend(messageOverride = "") {
    setSendErr("");
    if (!selected) return;
    const outgoing = messageOverride || message;
    if (!outgoing.trim()) {
      setSendErr("消息不能为空");
      return;
    }

    const plan = buildSendPlan(selected, outgoing.trim());
    setSending(true);
    setSendState(`发送中（${plan.kind}）...`);
    pushEvent(`发送请求已提交（${plan.kind}）`);

    try {
      const res = await webBridge.send(plan);
      setLastFailedMessage("");
      setLastFailedDiscarded(false);
      setLoginBandState(plan.kind === "steer-or-send" ? "loggedIn" : null);
      if (plan.kind === "steer-or-send") {
        setSendState(`已提交（${res?.outcome || "sent"}${res?.state ? `, state=${res.state}` : ""}）`);
      } else {
        setSendState("已发送，正在刷新历史...");
      }
      if (!messageOverride) setMessage("");
      await loadSessions();
      await loadHistory();
      setTimeout(() => {
        scrollHistoryToBottom();
        setSendState("");
      }, 1200);
    } catch (e: any) {
      const err = e as ApiError;
      const policy = classifySendFailure(err, plan as SendPlan);

      // Safe fallback path: steer unsupported/not implemented -> one /send attempt.
      if (policy.tryFallback && plan.kind === "steer-or-send") {
        setSendState("主路径不支持，尝试安全回退 /send...");
        try {
          await webBridge.send({
            kind: "send",
            sessionId: plan.sessionId,
            body: { message: outgoing.trim(), userAuthored: true },
          });
          setLastFailedMessage("");
          setLastFailedDiscarded(false);
          setSendState("回退到 /send 成功，正在刷新历史...");
          pushEvent("steer 不支持，已回退 /send 成功");
          if (!messageOverride) setMessage("");
          await loadSessions();
          await loadHistory();
          setTimeout(() => {
            scrollHistoryToBottom();
            setSendState("");
          }, 1200);
          return;
        } catch (fallbackErr: any) {
          const fe = fallbackErr as ApiError;
          setLastFailedMessage(outgoing.trim());
          setSendErr(`主路径失败：${policy.text}\n回退失败：${fe.status || ""} ${fe.code || ""} ${fe.message}`.trim());
          setSendState("发送失败，可重试");
          pushEvent(`发送失败: ${policy.text}`);
          pushEvent(`回退失败: ${fe.message}`);
          return;
        }
      }

      setLastFailedMessage(outgoing.trim());
      setLastFailedDiscarded(false);
      setSendErr(policy.text);
      setSendState(policy.allowRetry ? "发送失败，可重试" : "发送失败");

      // Important boundary: HTTP 401 here is BFF cookie auth, not agent account login.
      if (err.status === 401) {
        setLoginBandState(null);
        setAuthed(false);
        pushEvent("BFF 登录态失效，已返回登录流程");
      } else if (err.code === "CHAT_AUTH_REQUIRED") {
        setLoginBandState("signedOut");
      } else {
        setLoginBandState("failed");
      }

      pushEvent(`发送失败: ${policy.text}`);
    } finally {
      setSending(false);
    }
  }

  if (authed === null) {
    return <div className="boot">加载中...</div>;
  }

  if (!authed) {
    return (
      <div className="login-wrap">
        <section className="card login">
          <h1>ao-web</h1>
          <p className="muted">Desktop to Browser（Phase 1：Session / Chat）</p>
          <div className="row">
            <input value={token} onChange={(e) => setToken(e.target.value)} placeholder="输入 AO_WEB_LOGIN_TOKEN" type="password" />
            <button onClick={onLogin}>登录</button>
          </div>
          <p className="error">{loginErr}</p>
        </section>
      </div>
    );
  }

  return (
    <div className="app-root">
      <header className="top">
        <div>
          <h1>ao-web</h1>
          <p className="muted">复用 AO Desktop 交互范式（Web + Go BFF）</p>
        </div>
        <div className="conn">
          <span className={connErr ? "badge bad" : "badge ok"}>{connErr ? "连接异常" : "已连接"}</span>
        </div>
      </header>

      <main className="layout">
        <aside className="card left">
          <div className="row between">
            <h2>项目与会话</h2>
            <button onClick={() => void refreshAll()}>刷新</button>
          </div>

          <label className="muted label">项目</label>
          <select value={projectId} onChange={(e) => setProjectId(e.target.value)}>
            {projects.map((p) => (
              <option key={p.id} value={p.id}>{p.name} ({p.id})</option>
            ))}
          </select>

          <div className="sessions">
            {sessions.map((s) => (
              <button
                key={s.id}
                className={`session ${s.id === sessionId ? "active" : ""}`}
                onClick={() => void onSelectSession(s.id)}
              >
                <div className="name">{s.displayName || s.id}</div>
                <div className="meta">{s.kind} · {s.displayStatus || s.status || "-"}</div>
                <div className="meta">{s.mode || "-"} · {s.model || "-"}</div>
              </button>
            ))}
          </div>
        </aside>

        <SessionChatSurfaceCore
          sessionId={sessionId}
          selected={selected}
          turns={turns}
          events={events}
          historyRef={historyRef}
          captureHistoryAnchor={captureHistoryAnchor}
          restoreHistoryAnchor={restoreHistoryAnchor}
          message={message}
          sending={sending}
          sendState={sendState}
          sendErr={sendErr}
          lastFailedMessage={lastFailedMessage}
          lastFailedDiscarded={lastFailedDiscarded}
          loginBandState={loginBandState}
          onChangeMessage={setMessage}
          onSend={() => void onSend()}
          onRetry={() => void onSend(lastFailedMessage)}
          onAgentLoginAction={() => {
            setLoginBandState("waiting");
            setSendState("请在 agent 登录流程完成后点击重发");
          }}
          onSetFailedDiscarded={setLastFailedDiscarded}
        />
      </main>
    </div>
  );
}
