import { useCallback, useEffect, useRef, useState } from "react";
import {
  Alert,
  Box,
  Button,
  Chip,
  LinearProgress,
  MenuItem,
  Stack,
  TextField,
  Typography,
} from "@mui/material";
import SendOutlined from "@mui/icons-material/SendOutlined";
import OpenInNewRounded from "@mui/icons-material/OpenInNewRounded";
import RestartAltRounded from "@mui/icons-material/RestartAltRounded";
import { Panel } from "./Panel";
import { adminApi, formatTime } from "./adminApi";

// 后台直接赠送：填接收账号和套餐时长，跑完整个链路直到付款。
//
// 设计要点：
//   - 任务化。一次完整下单实测 15 秒以上（含询价、建单、tokenize、
//     提交、核实），同步请求会超时，所以提交后立刻返回 task_id，
//     页面按秒轮询。
//   - 失败必须说清"哪里错"。这一页存在的理由就是 2026-10-08 那次：
//     手动链接页把所有失败压成"该账号目前无法接收 Premium 赠送"，
//     实际可能是发送账号被 X 限流（code 37）、X 接口改了、
//     付款出站没配、套餐金额不匹配——完全不同的处置方式。
//     所以失败时直接展示分类、X 原始 code 与 message、以及该改什么。
//   - 付款证据警告。如果订单已产生 session 或已提交，失败提示会额外
//     提醒先核实 Stripe 是否已扣款，避免"看到失败就重试"造成重复扣款。

type Stage = {
  percent: number;
  message: string;
  at: number;
  done?: boolean;
  failed?: boolean;
  error?: string;
  category?: string;
  hint?: string;
  // 3DS / 银行验证待完成时，后端把当次订单的 Stripe 付款链接带上。
  checkout_url?: string;
};

type Diagnosis = {
  category: string;
  summary: string;
  detail: string;
  hint: string;
  x_code?: number;
  x_message?: string;
  stage?: string;
};

type Task = {
  id: string;
  username: string;
  recipient?: string;
  months: number;
  amount?: number;
  currency?: string;
  state: string; // queued | running | succeeded | failed
  stage: Stage;
  stages: Stage[];
  created: number;
  updated: number;
  session_id?: string;
  card_last4?: string;
  message?: string;
  diagnosis?: Diagnosis;
  // 同 Stage.checkout_url：失败但订单仍 open 时的 Stripe 付款链接。
  checkout_url?: string;
};

type Plan = { months: number; amount: number; currency: string };

// 后端给出的分类 → 中文标题。前端不重新判断，只做展示映射。
const CATEGORY_LABELS: Record<string, string> = {
  sender_not_authorised: "发送账号被 X 限制",
  operation_stale: "X 接口标识可能已变更",
  recipient_ineligible: "接收账号不可接收（已向X 核实）",
  probe_failed: "向 X 核实判据失败",
  recipient_not_found: "接收账号不存在",
  x_read_failure: "X 查询失败",
  // 侧栏那一项叫「付款出站」，正文就别叫「付款出口」——
  // 用户记住的是侧栏上的字，提示里换词会让人以为是两个东西。
  egress_unavailable: "付款出站不可用",
  price_mismatch: "价格不匹配",
  payment_paused: "付款已暂停",
  order_busy: "订单占用中",
  x_error: "X 返回错误",
  unknown: "未归类",
};

const STATE_LABELS: Record<string, { label: string; color: "default" | "primary" | "success" | "warning" | "error" }> = {
  queued: { label: "排队中", color: "default" },
  running: { label: "进行中", color: "primary" },
  succeeded: { label: "已付款", color: "success" },
  failed: { label: "失败", color: "error" },
};

export function GiftNowPanel({ disabled = false }: { disabled?: boolean }) {
  const [username, setUsername] = useState("");
  const [months, setMonths] = useState(3);
  const [plans, setPlans] = useState<Plan[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);
  // 区分"还没加载"与"加载完但确实为空"：前者显示占位而不是
  // "还没有赠送记录"，否则刚打开页面的人会以为真的没记录。
  const [tasksLoaded, setTasksLoaded] = useState(false);
  const [current, setCurrent] = useState<string>("");
  // 一键重置：失败后再次点「开始赠送」可能被卡死的订单记录挡回
  // （"creation retry budget is unavailable or exhausted"），运营需要一个
  // 面板出口而不是改库。
  const [resetting, setResetting] = useState(false);
  const [resetMsg, setResetMsg] = useState("");
  const pollRef = useRef<number | null>(null);
  // 提交守卫：同步生效，用来挡住连续点击。详见 start() 里的说明。
  const submitting = useRef(false);

  const loadTasks = useCallback(async () => {
    try {
      const d = await adminApi<{ tasks: Task[] }>("/api/admin/gift/tasks");
      setTasks(d.tasks ?? []);
      setTasksLoaded(true);
    } catch {
      // 列表刷新失败不打断当前任务，进度轮询自己会带出错误。
    }
  }, []);

  useEffect(() => {
    void loadTasks();
    adminApi<{ plans: Plan[] }>("/api/admin/gift/plans")
      .then((d) => {
        setPlans(d.plans ?? []);
        // 套餐只有一个时长时直接选中，省掉一次点击。
        if (d.plans?.length === 1) setMonths(d.plans[0].months);
      })
      .catch(() => setError("无法读取套餐配置。"));
  }, [loadTasks]);

  // 轮询目标：优先跟随 current（刚发起的那个），否则跟随列表里第一个
  // 未完成的任务。
  //
  // 第一版只认 current。切换到别的页面再回来时组件重新挂载、current 归零，
  // 正在跑的任务就失去了轮询 —— 界面停在旧状态，而按钮已经恢复可用，
  // 运营完全看不到刚才那单怎么了。所以要从任务列表里把未完成的捞回来。
  const pendingId =
    current || tasks.find((t) => t.state === "queued" || t.state === "running")?.id || "";

  useEffect(() => {
    if (!pendingId) {
      // 没有待办任务时，若按钮仍处于忙碌态说明状态丢了，解开它。
      setBusy((b) => (b ? false : b));
      return;
    }
    let stopped = false;
    const tick = async () => {
      try {
        const t = await adminApi<Task>(`/api/admin/gift/${pendingId}`);
        if (stopped) return;
        setTasks((prev) => [t, ...prev.filter((x) => x.id !== t.id)]);
        if (t.state === "succeeded" || t.state === "failed") {
          setCurrent("");
          setBusy(false);
        }
      } catch (e) {
        if (stopped) return;
        setError(e instanceof Error ? e.message : "读取任务状态失败。");
        setCurrent("");
        setBusy(false);
      }
    };
    void tick();
    pollRef.current = window.setInterval(() => void tick(), 2000);
    return () => {
      stopped = true;
      if (pollRef.current) window.clearInterval(pollRef.current);
      pollRef.current = null;
    };
  }, [pendingId]);

  const start = async () => {
    const name = username.trim().replace(/^@/, "");
    if (!name) {
      setError("请填写接收账号。");
      return;
    }
    // 🔴 提交守卫必须用 ref，不能只靠 busy 状态。
    //
    // setBusy(true) 是异步状态更新：React 要等本次事件处理完才重渲染。
    // 连续点击时，5 次 click 都在同一轮事件里派发，每次都读到上一次的
    // busy=false，于是全部进入 start() —— 实测发出 5 次 POST。
    // 这在付款页是真实风险：可能下五单。
    //
    // ref 是同步的，click 处理完立即生效，后续点击直接被挡住。
    if (submitting.current) return;
    submitting.current = true;
    setBusy(true);
    setError("");
    try {
      const r = await adminApi<{ task_id: string }>("/api/admin/gift", { username: name, months });
      setCurrent(r.task_id);
      setUsername("");
      await loadTasks();
    } catch (e) {
      setError(e instanceof Error ? e.message : "发起赠送失败。");
      setBusy(false);
    } finally {
      // 守卫在请求返回后释放：任务已受理，之后的"再点一次"是用户
      // 明确想发起第二个任务，不该被上一次的守卫拦下。
      submitting.current = false;
    }
  };

  // 重置该接收方名下卡死的失败订单。安全规则全在后端：
  // 只清不含付款证据的记录；3DS 挂起单、已提交、已成功的一律保留
  // 并在返回的 kept 里说明原因，前端只负责展示。
  const resetStuck = async () => {
    const name = username.trim().replace(/^@/, "");
    if (!name || resetting) return;
    setResetting(true);
    setResetMsg("");
    try {
      const r = await adminApi<{ cleared: number; kept?: string[]; message: string }>(
        "/api/admin/gift/reset",
        { username: name },
      );
      const kept = r.kept?.length
        ? ` 有 ${r.kept.length} 条记录因含付款证据被保留：${r.kept.join("；")}`
        : "";
      setResetMsg(r.message + kept);
      await loadTasks();
    } catch (e) {
      setResetMsg(e instanceof Error ? e.message : "重置失败，请稍后重试。");
    } finally {
      setResetting(false);
    }
  };

  return (
    <Panel
      id="gift-now"
      title="立即赠送"
      icon={<SendOutlined />}
      hint="填接收账号和套餐时长，后台跑完整流程直到付款。这会真的向 X 付款，请确认账号与时长无误。资格预检只是初判：预检不通过时系统会再向 X 的下单接口核实一次，以 X 的答复为准。"
      actions={
        <Chip
          size="small"
          variant="outlined"
          color="error"
          label="会真实扣款"
          sx={{ fontSize: 11.5 }}
        />
      }
    >
      <Stack
        component="form"
        spacing={2}
        onSubmit={(e) => {
          e.preventDefault();
          if (!busy) void start();
        }}
        sx={{ display: "grid", gap: 2, gridTemplateColumns: { xs: "1fr", sm: "2fr 1fr auto" }, alignItems: "start" }}
      >
        <TextField
          label="接收账号"
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          placeholder="例如 ABG19940928（不需要 @）"
          disabled={busy || disabled}
          size="small"
          slotProps={{ htmlInput: { maxLength: 15, autoComplete: "off" } }}
        />
        <TextField
          select
          label="套餐时长"
          value={months}
          onChange={(e) => setMonths(Number(e.target.value))}
          disabled={busy || disabled}
          size="small"
        >
          {plans.map((p) => (
            <MenuItem key={p.months} value={p.months}>
              {p.months} 个月 · {p.currency} {p.amount}
            </MenuItem>
          ))}
        </TextField>
        <Button
          type="submit"
          variant="contained"
          disabled={
            // 账号为空时也要禁用。第一版只看 busy/disabled/plans，
            // 于是空账号也能点，点完在 onSubmit 里才提示
            // "请填写接收账号" —— 白等一次往返，而且按钮可点的样子
            // 让人以为能直接提交。
            !username.trim() || busy || disabled || plans.length === 0
          }
          startIcon={<SendOutlined />}
          sx={{ minWidth: 132 }}
        >
          {busy ? "正在赠送…" : "开始赠送"}
        </Button>
      </Stack>

      {/* 一键重置入口。放在表单下方而不是失败卡片里：卡片是历史记录，
          运营此刻在输入框里填的就是想重试的账号，这里最顺手。 */}
      <Box sx={{ mt: 2, display: "flex", alignItems: "center", gap: 1.5, flexWrap: "wrap" }}>
        <Button
          size="small"
          variant="outlined"
          color="warning"
          disabled={resetting || busy || !username.trim()}
          startIcon={<RestartAltRounded />}
          onClick={() => void resetStuck()}
        >
          {resetting ? "正在重置…" : "重置赠送状态"}
        </Button>
        <Typography variant="caption" color="text.secondary">
          失败后再次赠送如提示鉴权失败或订单被占用，先点此清空该账号的失败订单记录，再重新发起。已提交付款的订单不会被清除。
        </Typography>
      </Box>
      {resetMsg && (
        <Alert severity="info" sx={{ mt: 1 }} onClose={() => setResetMsg("")}>
          {resetMsg}
        </Alert>
      )}

      {error && (
        <Alert severity="error" sx={{ mt: 2 }} onClose={() => setError("")}>
          {error}
        </Alert>
      )}

      {tasks.length > 0 ? (
        <Box sx={{ mt: 3 }}>
          <Typography variant="h3" component="h3" sx={{ fontSize: 12, fontWeight: 650, color: "text.secondary", letterSpacing: ".06em", textTransform: "uppercase", mb: 1.25 }}>
            最近任务
          </Typography>
          <Stack spacing={1.5}>
            {tasks.slice(0, 8).map((t) => (
              <TaskCard key={t.id} task={t} />
            ))}
          </Stack>
        </Box>
      ) : tasksLoaded ? (
        // 空状态要说清"这里本该有东西"，否则首次使用的人会以为页面坏了。
        // 但也要说清它不影响别的操作 —— 否则会让人以为必须先有历史。
        <Box sx={{ mt: 3, p: 2, borderRadius: 2, border: "1px dashed", borderColor: "divider" }}>
          <Typography variant="body2" color="text.secondary">
            还没有赠送记录。上面填好接收账号与套餐即可发起，任务完成后会显示在这里，便于回头核对结果。
          </Typography>
        </Box>
      ) : null}
    </Panel>
  );
}

function TaskCard({ task }: { task: Task }) {
  const state = STATE_LABELS[task.state] ?? { label: task.state, color: "default" as const };
  const d = task.diagnosis;
  return (
    <Box
      sx={{
        border: 1,
        borderColor: task.state === "failed" ? "error.main" : "divider",
        borderRadius: 2,
        p: 2,
        bgcolor: task.state === "failed" ? "action.hover" : "background.paper",
      }}
    >
      <Stack direction="row" alignItems="center" spacing={1.25} sx={{ mb: 0.75, flexWrap: "wrap", rowGap: 0.75 }}>
        <Typography sx={{ fontWeight: 650, fontSize: 14 }}>@{task.username}</Typography>
        <Chip size="small" variant="outlined" label={`${task.months} 个月`} />
        <Chip size="small" color={state.color} label={state.label} />
        {task.card_last4 && <Chip size="small" variant="outlined" label={`尾号 ${task.card_last4}`} />}
        <Typography variant="caption" color="text.secondary" sx={{ ml: "auto" }}>
          {formatTime(task.created)}
        </Typography>
      </Stack>

      {task.state === "running" && (
        <>
          <Typography variant="body2" sx={{ mb: 1 }}>
            {task.stage?.message ?? "处理中…"}
          </Typography>
          <LinearProgress
            variant={task.stage?.percent > 0 ? "determinate" : "indeterminate"}
            value={Math.min(100, task.stage?.percent ?? 0)}
            sx={{ height: 6, borderRadius: 3 }}
          />
        </>
      )}

      {task.state === "queued" && (
        <Typography variant="body2" color="text.secondary">
          {task.stage?.message ?? "排队中…"}
        </Typography>
      )}

      {task.state === "succeeded" && (
        <Alert severity="success" sx={{ mt: 0.5 }}>
          {task.message}
        </Alert>
      )}

      {task.state === "failed" && d && (
        <Alert severity="error" sx={{ mt: 0.5 }}>
          <Typography sx={{ fontWeight: 650, mb: 0.5 }}>
            {CATEGORY_LABELS[d.category] ?? d.category}
            {d.x_code ? `（X code ${d.x_code}）` : ""}
          </Typography>

          <Typography variant="body2" sx={{ mb: 0.75 }}>
            {d.summary}
          </Typography>

          {/* 预检只是一个布尔字段，不能当结论。这里显式说明结论的来源，
              避免运营看到"不支持接收"就去换接收账号 —— 2026-10-08 的真实原因
              是发送账号被限，换接收方完全没用。 */}
          <Alert severity="info" icon={false} sx={{ mb: 1, py: 0.25, bgcolor: "action.hover" }}>
            <Typography variant="caption" display="block">
              结论来源：已向 X 的下单接口核实，不是只看premium_gifting_eligible 字段。
            </Typography>
          </Alert>

          {d.stage && (
            <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.75 }}>
              出错阶段：{d.stage}
            </Typography>
          )}

          {d.x_message && (
            <Typography
              variant="caption"
              component="pre"
              sx={{
                display: "block",
                m: 0,
                mb: 0.75,
                p: 1,
                borderRadius: 1,
                bgcolor: "action.hover",
                fontFamily: "monospace",
                fontSize: 11.5,
                whiteSpace: "pre-wrap",
                overflowWrap: "anywhere",
              }}
            >
              X: {d.x_message}
            </Typography>
          )}

          <Typography variant="caption" display="block" sx={{ mb: 0.75, overflowWrap: "anywhere" }}>
            原始错误：{d.detail}
          </Typography>

          {/* 3DS / 银行验证待完成：订单还活着。把 Stripe 付款链接直接贴在
              失败卡片上，运营点开完成验证即可 —— 不用去 vault、Stripe 后台
              或服务日志里翻记录（2026-10-12 的教训：页面只说"未完成"，
              运营完全不知道该干什么）。 */}
          {(task.checkout_url || task.stage?.checkout_url) && (
            <Box sx={{ mb: 1, p: 1, border: 1, borderColor: "warning.main", borderRadius: 1 }}>
              <Typography variant="body2" sx={{ fontWeight: 650, mb: 0.5 }}>
                订单仍在等待银行验证（未作废、未重复扣款）
              </Typography>
              <TextField
                fullWidth
                size="small"
                label="Stripe 付款链接"
                value={task.checkout_url || task.stage?.checkout_url}
                slotProps={{ input: { readOnly: true } }}
                onFocus={(e) => e.target.select()}
                sx={{ mb: 0.75 }}
              />
              <Button
                component="a"
                href={task.checkout_url || task.stage?.checkout_url}
                target="_blank"
                rel="noopener noreferrer"
                variant="contained"
                color="warning"
                startIcon={<OpenInNewRounded />}
              >
                打开完成银行验证（3DS）
              </Button>
              <Typography variant="caption" color="text.secondary" display="block" sx={{ mt: 0.5 }}>
                完成验证后回到本页等待系统核对，切勿重复发起赠送。
              </Typography>
            </Box>
          )}

          <Typography variant="body2" sx={{ fontWeight: 600 }}>
            该怎么改：{d.hint}
          </Typography>
        </Alert>
      )}

      {task.stages?.length > 1 && (
        <Box sx={{ mt: 1.5 }}>
          <Typography variant="caption" color="text.secondary" display="block" sx={{ mb: 0.5 }}>
            流程轨迹
          </Typography>
          <Stack spacing={0.25}>
            {task.stages.map((s, i) => (
              <Typography
                key={`${s.at}-${i}`}
                variant="caption"
                sx={{
                  color: s.failed ? "error.main" : "text.secondary",
                  fontFamily: "monospace",
                  fontSize: 11.5,
                }}
              >
                {formatTime(s.at)} · {s.percent}% · {s.message}
              </Typography>
            ))}
          </Stack>
        </Box>
      )}
    </Box>
  );
}