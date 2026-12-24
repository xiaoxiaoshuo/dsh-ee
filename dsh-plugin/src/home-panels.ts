import { createElement as h, useState, useEffect } from "react";
import { appTileIcon, type SidebarCRM } from "./apps-view.js";
import type { CatalogApp } from "./skills.js";
import { t } from "./i18n/index.js";
import {
  departmentOptions,
  departmentLinks,
  sidebarDestinations,
  previewDuties,
  type HomeCard,
  type HomeData,
  type HomeDepartment,
  type HomeState,
  type Referral,
} from "./home-model.js";

// Same answer order as the employee homepage requirement, with no prefilled
// scores. Unknown answers must remain unknown until a manager confirms them.
const questions = [
  ["年营收增速与老客复购", "增速放缓或下滑", "增速 10–25%", "增速超过 25% 且复购稳定"],
  ["主品标准化与毛利稳定", "纯代加工，毛利低", "加工和品牌并行", "自有品牌占比超过 40%"],
  ["产能利用率与扩产诉求", "低于 60%", "60–80%", "超过 80%，拟扩产"],
  ["收粮现款和下游账期差", "错配 45–90 天", "账期差 15–45 天", "账期差小于 15 天"],
  ["旺季峰值垫资授信覆盖", "缺口超过 400 万元", "覆盖 60–80%", "完全覆盖"],
  ["原粮、加工、成品三账分算", "未分账", "月底手工拆分", "独立分账日结"],
  ["财务、采购、销售、品控齐备", "多岗兼职", "缺一个专业部门", "四部门专人齐备"],
  ["关键岗位缺口与顶岗", "缺品控合规岗", "计划补招，兼岗过渡", "已配专人或数字员工"],
  ["日常审批与台账协作", "纸质或口头审批", "部分群聊流转", "线上 OA 全流程"],
  ["含水折粮与出米率波动", "低于 63%，损耗高", "手工折价", "自动折粮，稳定在 65% 以上"],
  ["上游种植合作社集中度", "单一来源", "依赖区域粮贩", "多点签约采购"],
  ["下游渠道结构均衡度", "急需拓新买家", "单一渠道为主", "多渠道均衡"],
  ["绿色认证与商超检测报告", "尚未取证", "部分报告缺项", "认证齐全，未临期"],
  ["购销合同异议期规范度", "无书面合同", "缺少复检异议期", "法务模板全覆盖"],
  ["工艺与制度知识库沉淀", "依赖老员工传授", "散落在电脑或网盘", "已入库并按权限管理"],
] as const;

export const btn = (label: string, click: () => void, cls = "", disabled = false, extra: any = {}) =>
  h("button", { type: "button", className: cls, onClick: click, disabled, ...extra }, label);

export function renderCards(cards: HomeCard[], busy: boolean, open: (card: HomeCard) => void) {
  return h(
    "div",
    { className: "ee-grid" },
    ...cards.map((c) => {
      const label = { open: "马上用", enable: "启用", authorize: "去授权", request: "申请使用", details: "查看详情" }[c.action];
      const tag = {
        open: c.reason ?? "企业应用",
        enable: "自主启用",
        authorize: "待授权",
        request: "需申请权限",
        details: "缺少依赖",
      }[c.action];
      return h(
        "article",
        { className: "ee-card", key: c.kind + "/" + c.name, "data-ee-card": c.name },
        appTileIcon(h, c, 34),
        h(
          "div",
          { className: "ee-card-main" },
          h(
            "div",
            { className: "ee-card-name", title: c.title + "　/" + c.name },
            h("span", { className: "ee-cut" }, c.title),
            h("span", { className: "ee-muted ee-cut", dir: "ltr" }, "/" + c.name),
          ),
          h("div", { className: "ee-card-desc ee-cut", title: c.description }, c.description || "/" + c.name),
          h(
            "div",
            { className: "ee-card-action" },
            h("span", { className: "ee-tag ee-cut" + (["request", "authorize"].includes(c.action) ? " ee-caution" : "") }, tag),
            btn(label, () => open(c), c.action === "open" ? "ee-go" : "", busy, { "aria-label": label + " " + c.title }),
          ),
        ),
      );
    }),
  );
}

function memberSelect(members: HomeDepartment[], selected: string, choose: (id: string) => void, busy: boolean) {
  if (!members.length) return null;
  const active = members.some((d) => d.id === selected);
  return h(
    "select",
    {
      className: "ee-members",
      "aria-label": "成员部门",
      "data-active": active ? "" : undefined,
      value: active ? selected : "",
      disabled: busy,
      title: "按成员资料中的部门名称筛选推荐，不变更人员归属",
      onChange: (event: any) => choose(event.target.value),
    },
    h("option", { value: "", disabled: true }, "成员部门"),
    ...members.map((d) => h("option", { key: d.id, value: d.id }, d.name)),
  );
}

function DepartmentLinks({ accountDepartment, readBase }: { accountDepartment?: string; readBase: () => Promise<unknown> }) {
  const [links, setLinks] = useState<ReturnType<typeof departmentLinks> | undefined>(undefined);
  useEffect(() => {
    let active = true;
    void readBase()
      .then(departmentLinks)
      .catch(() => [])
      .then((destinations) => {
        if (active) setLinks(destinations);
      });
    return () => {
      active = false;
    };
  }, []);
  return h(
    "div",
    { className: "ee-dept-links", "data-ee-department-links": "" },
    h(
      "div",
      { className: "ee-flex" },
      h("strong", null, "账号部门 · " + (accountDepartment || "未分配")),
      !links
        ? h("span", null, "正在读取后台地址…")
        : links.length
          ? links.map(({ name, url }) =>
              h("a", { key: name, href: url, target: "_blank", rel: "noopener noreferrer", title: "在后台打开" + name }, name),
            )
          : h("span", null, "未获取到后台地址，请检查企业连接设置。"),
    ),
    h(
      "div",
      { className: "ee-muted" },
      "后台使用浏览器登录的账号，飞书同步需在后台确认。此处筛选只调整本页推荐，保存职责和企业诊断需要新版首页接口。",
    ),
  );
}

export function DutyPreview({
  selected,
  choose,
  busy,
  accountDepartment,
  readBase,
  readMembers,
}: {
  selected: string;
  choose: (name: string) => void;
  busy: boolean;
  accountDepartment?: string;
  readBase: () => Promise<unknown>;
  readMembers?: () => Promise<string[]>;
}) {
  const [added, setAdded] = useState<string[]>([]);
  const [explain, setExplain] = useState(false);
  const [members, setMembers] = useState<HomeDepartment[]>([]);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState("");
  const loadMembers = async () => {
    if (!readMembers || pending) return;
    setPending(true);
    setMessage("");
    try {
      const names = await readMembers();
      const rows = names.map((name) => ({ id: "member/" + name, name }));
      setMembers(rows);
      if (!rows.length) setMessage("部门统计中没有已分配的部门。");
      if (selected.startsWith("member/") && !rows.some((d) => d.id === selected)) choose("");
    } catch {
      setMembers([]);
      if (selected.startsWith("member/")) choose("");
      setMessage("读取失败，请检查设备管理模式和部门统计权限。");
    } finally {
      setPending(false);
    }
  };
  const duties = [...previewDuties.slice(0, 3), ...added];
  return h(
    "div",
    { "data-ee-departments": "", "data-ee-duty-preview": "" },
    h(
      "div",
      { className: "ee-dept ee-flex", role: "group", "aria-label": "职责部门" },
      h("span", { className: "ee-muted" }, "职责部门"),
      ...["", ...duties].map((name) =>
        btn(name || "全部", () => choose(name), "ee-chip", busy, { key: name, "aria-pressed": selected === name }),
      ),
      ...previewDuties
        .filter((name) => !duties.includes(name))
        .map((name) =>
          btn(
            "＋ " + name,
            () => {
              setAdded((prev) => (prev.includes(name) ? prev : [...prev, name]));
              choose(name);
            },
            "ee-chip ee-add",
            busy,
            { key: name, title: "临时添加到本页，不修改企业设置" },
          ),
        ),
      readMembers ? memberSelect(members, selected, choose, busy || pending) : null,
      readMembers && (!members.length || explain)
        ? btn(
            pending ? "读取中…" : members.length ? "刷新部门" : "读取成员部门",
            () => void loadMembers(),
            "ee-text",
            busy || pending,
          )
        : null,
      !readMembers
        ? h("span", { className: "ee-muted ee-preview-note", title: "切换只调整本页推荐，刷新后恢复" }, "本页筛选")
        : null,
      btn("部门与同步" + (explain ? " ▴" : " ▾"), () => setExplain(!explain), "ee-text ee-portal", false, {
        "aria-expanded": explain,
        style: readMembers ? { marginLeft: "auto" } : undefined,
        title: "查看账号部门、成员管理和飞书同步入口",
      }),
    ),
    message ? h("div", { className: "ee-muted ee-preview-info", role: "status" }, message) : null,
    explain ? h(DepartmentLinks, { accountDepartment, readBase }) : null,
  );
}

export function DepartmentPanel(props: {
  data: HomeData;
  busy: boolean;
  choose: (id: string) => void;
  save: (kind: "sync" | "profile", data: Record<string, unknown>) => Promise<boolean>;
}) {
  const { data, busy } = props;
  const [panel, setPanel] = useState("");
  const [answers, setAnswers] = useState<number[]>([]);
  const [version, setVersion] = useState(0);
  const start = (next: string) => {
    setAnswers(data.answers?.slice() || []);
    setPanel(next === panel ? "" : next);
    setVersion(data.diagnosis.version);
  };
  const save = async (payload: Record<string, unknown>) => {
    const sync = panel === "sync";
    if (await props.save(sync ? "sync" : "profile", sync ? { confirm: true } : { ...payload, version })) setPanel("");
  };
  if (!data.manage && !data.needs_admin) return null;
  const stale = version !== data.diagnosis.version;
  const external = data.mode === "feishu";
  const depts = external && !data.manage ? [] : (data.departments ?? []);
  const selected = data.department;
  const close = btn("取消", () => setPanel(""), "ee-text", busy);
  const choose =
    external && depts.length
      ? h(
          "select",
          { "aria-label": "飞书职责部门", value: selected, onChange: (e: any) => props.choose(e.target.value), disabled: busy },
          ...departmentOptions(depts).map((d) => h("option", { key: d.id, value: d.id }, d.title)),
        )
      : [
          ...(!external
            ? [btn("全部", () => props.choose("all"), "ee-chip", busy, { key: "all", "aria-pressed": !selected })]
            : []),
          ...depts.map((d) =>
            btn(d.name, () => props.choose(d.id), "ee-chip", busy, { key: d.id, "aria-pressed": selected === d.id }),
          ),
        ];
  if (!data.manage) {
    return h(
      "div",
      { "data-ee-departments": "", "data-ee-readonly": "" },
      h(
        "div",
        { className: "ee-dept ee-flex", role: "group", "aria-label": external ? "飞书部门" : "职责部门" },
        h("span", { className: "ee-muted" }, external ? "飞书部门" : "职责部门"),
        depts.length ? choose : h("span", null, selected || "未分配部门"),
        h("span", { className: "ee-muted ee-preview-note" }, depts.length ? "仅调整推荐" : "开启管理模式后可切换部门"),
      ),
    );
  }
  let edit = null;
  if (panel && stale) {
    edit = h("div", { className: "ee-panel ee-flex", role: "status" }, "其他管理者已更新诊断，请重新打开。", close);
  } else if (panel === "diagnosis") {
    edit = h(
      "div",
      { className: "ee-panel" },
      h("strong", null, "企业诊断 · " + answers.filter(Boolean).length + "/15"),
      h("p", { className: "ee-muted" }, "保存后将更新全公司的首页推荐。没有确认的项目请保留「未确认」。"),
      h(
        "div",
        { className: "ee-diagnosis" },
        ...questions.map(([question, ...options], i) =>
          h(
            "label",
            { key: i },
            "Q" + (i + 1) + "　" + question,
            h(
              "select",
              {
                value: answers[i] || 0,
                disabled: busy,
                onChange: (e: any) => {
                  const next = answers.slice();
                  next[i] = Number(e.target.value);
                  setAnswers(next);
                },
              },
              ...["未确认", ...options].map((label, value) => h("option", { key: value, value }, label)),
            ),
          ),
        ),
      ),
      h(
        "div",
        { className: "ee-flex" },
        btn("保存并重算", () => void save({ answers }), "ee-go", busy || answers.length !== 15),
        close,
      ),
    );
  } else if (panel === "sync") {
    edit = h(
      "div",
      { className: "ee-panel" },
      h("strong", null, "确认完整同步飞书通讯录？"),
      h("p", null, "将按后台配置更新企业账号、组织和角色映射。启用离职禁用策略时，确认离职的账号将被停用。"),
      h(
        "div",
        { className: "ee-flex" },
        btn("确认同步", () => void save({}), "ee-go", busy),
        close,
      ),
    );
  } else if (panel) {
    edit = h(
      "div",
      { className: "ee-panel" },
      h("strong", null, "添加「" + panel + "」职责部门"),
      h(
        "p",
        null,
        "只调整企业推荐，不会授予成员权限。" + (panel === "品控合规" ? "确认已配专人或数字员工后，才会更新诊断 Q8。" : ""),
      ),
      h(
        "div",
        { className: "ee-flex" },
        btn("只添加部门", () => void save({ department: panel }), "", busy),
        panel === "品控合规"
          ? btn("已配岗，添加并更新 Q8", () => void save({ department: panel, staffed: true }), "ee-go", busy)
          : null,
        close,
      ),
    );
  }
  return h(
    "div",
    { "data-ee-departments": "" },
    h(
      "div",
      { className: "ee-dept ee-flex", role: "group", "aria-label": external ? "飞书部门" : "职责部门" },
      h("span", { className: "ee-muted" }, external ? "飞书部门" : "职责部门"),
      choose,
      !external
        ? (data.addable ?? []).map((name) => btn("＋ " + name, () => start(name), "ee-chip ee-add", busy, { key: name }))
        : null,
      !external ? memberSelect(data.member_departments ?? [], selected, props.choose, busy) : null,
      external || data.can_sync_feishu ? btn("同步飞书", () => start("sync"), "ee-text", busy) : null,
      btn("企业诊断 " + data.diagnosis.confirmed + "/15", () => start("diagnosis"), "ee-text", busy, {
        style: { marginLeft: "auto" },
        "aria-expanded": panel === "diagnosis",
      }),
    ),
    edit,
  );
}

export function portalRow(state: HomeState, compact = false) {
  const dest = sidebarDestinations(state);
  if (!dest) return null;
  const target = { target: "_blank", rel: "noopener noreferrer" };
  const admin = t("appsView.adminPortal");
  const knowledge = t("appsView.knowledgePortal");
  const count = dest.count === undefined ? "" : t("appsView.knowledgeGaps", { count: dest.count });
  if (compact) {
    const iconLink = (href: string, label: string, path: string) =>
      h("a", { ...target, href, title: label, "aria-label": label },
        h("svg", { "aria-hidden": true, width: 18, height: 18, viewBox: "0 0 24 24", fill: "none",
          stroke: "currentColor", strokeWidth: 1.7, strokeLinecap: "round", strokeLinejoin: "round" },
          h("path", { d: path })));
    return h("nav", { "data-ee-links": "compact", "data-ee-portal": "compact", "aria-label": t("appsView.portalLinks") },
      iconLink(dest.admin, admin, "M3 4h18v16H3z M3 9h18 M9 9v11 M13 13h4 M13 16h2"),
      iconLink(dest.knowledge, knowledge + count, "M12 6C9 4 5 4 2 5v14c3-1 7-1 10 1 3-2 7-2 10-1V5c-3-1-7-1-10 1Z M12 6v14"));
  }
  return h(
    "nav",
    { "data-ee-portal": "", "aria-label": t("appsView.portalLinks") },
    h(
      "a",
      { ...target, href: dest.admin, title: admin },
      h("span", { className: "ee-portal-icon", "aria-hidden": true }, "⚙︎"),
      h("span", { className: "ee-clip" }, admin),
    ),
    h("span", { "aria-hidden": true, className: "ee-portal-sep" }, "·"),
    h(
      "a",
      { ...target, href: dest.knowledge, title: knowledge + count },
      h("span", { className: "ee-clip" }, knowledge + count),
      h("span", { className: "ee-portal-arrow", "aria-hidden": true }, "↗"),
    ),
  );
}

export function HomeLinks({
  state,
  collapsed,
  inbox,
  render,
  apps,
}: {
  state: HomeState;
  collapsed: boolean;
  inbox: (id?: number) => Promise<Referral[]>;
  render: (crm?: SidebarCRM) => any;
  apps: CatalogApp[];
}) {
  const [items, setItems] = useState<Referral[] | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const data = state.data;
  const portal = portalRow(state);
  const crm = collapsed ? undefined : data?.crm;
  if (!portal && !crm) return render();
  const fetchItems = async (id?: number) => {
    setBusy(true);
    setNotice("");
    try {
      setItems(await inbox(id));
    } catch {
      setNotice("无法读取待核线索，请刷新后重试");
      setItems(undefined);
    } finally {
      setBusy(false);
    }
  };
  const inline = crm && apps.some((a) => a.name === crm.name);
  const label = t("appsView.leads");
  const trigger = crm
    ? h(
        "button",
        {
          type: "button",
          className: inline ? "ee-inbox-toggle" : "ee-link",
          disabled: busy,
          "aria-expanded": !!items,
          title: label,
          "aria-label": label + "（" + crm.unread + "）",
          onClick: () => (items ? setItems(undefined) : void fetchItems()),
        },
        inline ? null : label,
        crm.unread > 0
          ? h("span", { className: "ee-unread" }, crm.unread > 99 ? "99+" : String(crm.unread))
          : h("span", { "aria-hidden": true, className: "ee-fold" }),
      )
    : null;
  return h(
    "div",
    null,
    render(inline ? { name: crm.name, button: trigger } : undefined),
    h(
      "section",
      { "data-ee-links": "" },
      inline ? null : trigger,
      crm && items
        ? h(
            "div",
            { className: "ee-inbox" },
            items.length
              ? items.map((i) =>
                  h(
                    "div",
                    { key: i.id, className: "ee-lead" },
                    h("div", null, i.question),
                    btn("标为已读", () => void fetchItems(i.id), "ee-text", busy),
                  ),
                )
              : h("div", { className: "ee-muted" }, "暂无未读线索"),
          )
        : null,
      notice ? h("div", { role: "status" }, notice) : null,
      portal,
    ),
  );
}
