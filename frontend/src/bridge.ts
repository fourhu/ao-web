export class ApiError extends Error {
  status: number;
  payload: any;
  code: string;
  error: string;
  requestId: string;

  constructor(message: string, status = 0, payload: any = null) {
    super(message);
    this.status = status;
    this.payload = payload;
    this.code = payload?.code || "";
    this.error = payload?.error || "";
    this.requestId = payload?.requestId || "";
  }
}

export type Session = {
  id: string;
  displayName?: string;
  kind?: string;
  status?: string;
  displayStatus?: string;
  mode?: string;
  model?: string;
  harness?: string;
  roleAgent?: string;
  updatedAt?: string;
  activity?: {
    state?: string;
    lastActivityAt?: string;
  };
};

export type SessionHistoryTurn = {
  userRequest?: string;
  assistantResponse?: string;
  agentResponse?: string;
  createdAt?: string;
  updatedAt?: string;
  unfinished?: boolean;
};

export type SendPlan =
  | { kind: "send"; sessionId: string; body: { message: string; userAuthored: true } }
  | { kind: "steer-or-send"; sessionId: string; body: { text: string } };

export function buildSendPlan(session: Session | null, message: string): SendPlan {
  if (session?.mode === "chat") {
    return { kind: "steer-or-send", sessionId: session.id, body: { text: message } };
  }
  return { kind: "send", sessionId: session?.id || "", body: { message, userAuthored: true } };
}

export function assistantTextFromTurn(turn: SessionHistoryTurn): string {
  const assistantText = turn.assistantResponse || turn.agentResponse || "";
  const unfinished = turn.unfinished ? "\n[进行中: 尚未完成]" : "";
  return `${assistantText}${unfinished}`.trim();
}

async function request(path: string, options: RequestInit = {}) {
  let res: Response;
  try {
    res = await fetch(path, {
      credentials: "include",
      headers: {
        ...(options.body ? { "Content-Type": "application/json" } : {}),
        ...(options.headers || {}),
      },
      ...options,
    });
  } catch (e: any) {
    throw new ApiError(`network error: ${e?.message || e}`, 0, null);
  }

  const text = await res.text();
  let body: any = null;
  try {
    body = text ? JSON.parse(text) : null;
  } catch {
    body = text;
  }

  if (!res.ok) {
    const msg = typeof body === "string" ? body : body?.message || body?.error || `${res.status}`;
    throw new ApiError(msg, res.status, typeof body === "object" ? body : null);
  }

  return body;
}

export const webBridge = {
  async checkAuth(): Promise<boolean> {
    try {
      const me = await request("/auth/me");
      return !!me?.authenticated;
    } catch {
      return false;
    }
  },
  login(token: string) {
    return request("/auth/login", {
      method: "POST",
      body: JSON.stringify({ token }),
    });
  },
  listProjects() {
    return request("/api/v1/projects") as Promise<{ projects: Array<{ id: string; name: string }> }>;
  },
  listSessions(projectId: string) {
    const q = new URLSearchParams({ project: projectId, active: "true" });
    return request(`/api/v1/sessions?${q.toString()}`) as Promise<{ sessions: Session[] }>;
  },
  getSessionHistory(sessionId: string, limit = 20) {
    return request(`/api/v1/sessions/${encodeURIComponent(sessionId)}/history?limit=${limit}`) as Promise<{ turns: SessionHistoryTurn[] }>;
  },
  send(plan: SendPlan) {
    if (plan.kind === "steer-or-send") {
      return request(`/api/v1/sessions/${encodeURIComponent(plan.sessionId)}/conversation/steer-or-send`, {
        method: "POST",
        body: JSON.stringify(plan.body),
      });
    }
    return request(`/api/v1/sessions/${encodeURIComponent(plan.sessionId)}/send`, {
      method: "POST",
      body: JSON.stringify(plan.body),
    });
  },
};
