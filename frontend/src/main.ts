import {Events, Window} from "@wailsio/runtime";
import {
    CheckUpdate,
    DefaultPrompt,
    DescribeEndpoint,
    GenerateTestCases,
    GetSettings,
    InstallUpdate,
    RunTestCases,
    SaveSettings,
    SaveReport,
    ScanProject,
    SelectProject,
    StopGenerate,
} from "../bindings/testtool/appservice";
import type {Endpoint, Provider, Settings, TestCase, TestResult, UpdateInfo} from "../bindings/testtool/models";

const projectPath = el("projectPath");
const filterInput = el("filter") as HTMLInputElement;
const selectAll = el("selectAll") as HTMLInputElement;
const untestedCount = el("untestedCount");
const failedCount = el("failedCount");
const testedCount = el("testedCount");
const tabUntested = el("tabUntested");
const tabFailed = el("tabFailed");
const tabTested = el("tabTested");
let listTab: "untested" | "failed" | "tested" = "untested";
const endpointList = el("endpoints");
const streamView = el("stream");
const caseList = el("cases");
const resultList = el("results");
const selectCases = el("selectCases") as HTMLInputElement;
const caseNormalTab = el("caseNormal");
const caseBoundaryTab = el("caseBoundary");
const resultNormalTab = el("resultNormal");
const resultBoundaryTab = el("resultBoundary");
const caseNormalCount = el("caseNormalCount");
const caseBoundaryCount = el("caseBoundaryCount");
const resultNormalCount = el("resultNormalCount");
const resultBoundaryCount = el("resultBoundaryCount");
const status = el("status");
const aiBase = el("aiBase") as HTMLInputElement;
const aiModel = el("aiModel") as HTMLInputElement;
const aiKey = el("aiKey") as HTMLInputElement;
const testBase = el("testBase") as HTMLInputElement;
const testToken = el("testToken") as HTMLInputElement;
const usernameInput = el("username") as HTMLInputElement;
const passwordInput = el("password") as HTMLInputElement;
const captchaInput = el("captcha") as HTMLInputElement;
const modeLocal = el("modeLocal") as HTMLButtonElement;
const modeCloud = el("modeCloud") as HTMLButtonElement;
const stopButton = el("stop") as HTMLButtonElement;
const pickButton = el("pick") as HTMLButtonElement;
const scanButton = el("scan") as HTMLButtonElement;
const genButton = el("gen") as HTMLButtonElement;
const runButton = el("run") as HTMLButtonElement;
const reportButton = el("report") as HTMLButtonElement;
const promptOkButton = el("promptOk") as HTMLButtonElement;
const promptResetButton = el("promptReset") as HTMLButtonElement;

const actionButtons = [pickButton, scanButton, genButton, runButton, reportButton, promptOkButton, promptResetButton];

async function guard(button: HTMLButtonElement, loadingText: string, work: () => Promise<void>, ignoreBusy = false) {
    if (button.dataset.loading === "1" || (busy && !ignoreBusy)) {
        return;
    }
    const ownsBusy = !busy;
    if (ownsBusy) {
        busy = true;
    }
    const previous = button.textContent ?? "";
    button.dataset.loading = "1";
    button.disabled = true;
    button.classList.add("is-loading");
    button.textContent = loadingText;
    for (const peer of actionButtons) {
        if (peer === button || peer.dataset.peerLocked === "1") {
            continue;
        }
        peer.dataset.peerLocked = "1";
        peer.dataset.peerDisabled = peer.disabled ? "1" : "0";
        peer.disabled = true;
    }
    try {
        await work();
    } finally {
        button.textContent = previous;
        button.classList.remove("is-loading");
        delete button.dataset.loading;
        button.disabled = false;
        for (const peer of actionButtons) {
            if (peer.dataset.peerLocked !== "1") {
                continue;
            }
            peer.disabled = peer.dataset.peerDisabled === "1";
            delete peer.dataset.peerLocked;
            delete peer.dataset.peerDisabled;
        }
        if (ownsBusy) {
            busy = false;
        }
        if (!reportButton.hidden && reportButton.dataset.loading !== "1") {
            reportButton.disabled = false;
        }
        stopButton.disabled = !busy;
    }
}

let settings: Settings | null = null;
let mode: "local" | "cloud" = "local";
let endpoints: Endpoint[] = [];
const picked = new Set<string>();
let testedKeys = new Set<string>();
let failedKeys = new Set<string>();
let testedRoot = "";
let cases: TestCase[] = [];
const chosenCaseIds = new Set<string>();
let caseTab: "normal" | "boundary" = "normal";
let resultTab: "normal" | "boundary" = "normal";
let busy = false;

function el(id: string): HTMLElement {
    const node = document.getElementById(id);
    if (!node) {
        throw new Error("缺少节点 " + id);
    }
    return node;
}

function messageOf(err: unknown): string {
    if (err instanceof Error) {
        return err.message;
    }
    return String(err);
}

function setStatus(text: string) {
    status.textContent = text;
}

function activeProvider(): Provider {
    if (!settings) {
        return {baseURL: "", apiKey: "", model: ""};
    }
    return mode === "cloud" ? settings.cloud : settings.local;
}

function readFormIntoSettings() {
    if (!settings) {
        return;
    }
    const provider: Provider = {
        baseURL: aiBase.value.trim(),
        apiKey: aiKey.value,
        model: aiModel.value.trim(),
    };
    if (mode === "cloud") {
        settings.cloud = provider;
    } else {
        settings.local = provider;
    }
    settings.mode = mode;
    settings.testBaseURL = testBase.value.trim();
    settings.token = testToken.value.trim();
    settings.username = usernameInput.value.trim();
    settings.password = passwordInput.value;
    settings.captcha = captchaInput.value.trim();
}

function showProvider() {
    const provider = activeProvider();
    aiBase.value = provider.baseURL;
    aiModel.value = provider.model;
    aiKey.value = provider.apiKey;
    modeLocal.classList.toggle("is-on", mode !== "cloud");
    modeCloud.classList.toggle("is-on", mode === "cloud");
}

function setMode(next: "local" | "cloud") {
    readFormIntoSettings();
    mode = next;
    if (settings) {
        settings.mode = next;
    }
    showProvider();
}

function endpointKey(method: string, path: string): string {
    return method.toUpperCase() + " " + path;
}

function isTested(ep: Endpoint): boolean {
    return testedKeys.has(endpointKey(ep.method, ep.path));
}

function isFailed(ep: Endpoint): boolean {
    return failedKeys.has(endpointKey(ep.method, ep.path));
}

function loadStoredKeys(name: string): Set<string> {
    try {
        const raw = localStorage.getItem(name);
        const keys = raw ? JSON.parse(raw) as string[] : [];
        return new Set(keys);
    } catch {
        return new Set();
    }
}

function loadTested(root: string) {
    testedRoot = root;
    testedKeys = loadStoredKeys("tt-tested:" + root);
    failedKeys = loadStoredKeys("tt-failed:" + root);
    for (const key of failedKeys) {
        testedKeys.delete(key);
    }
}

function saveTested() {
    if (!testedRoot) {
        return;
    }
    localStorage.setItem("tt-tested:" + testedRoot, JSON.stringify([...testedKeys]));
    localStorage.setItem("tt-failed:" + testedRoot, JSON.stringify([...failedKeys]));
}

function requestPath(url: string): string {
    try {
        return new URL(url).pathname;
    } catch {
        return "";
    }
}

function endpointKeysForResult(result: TestResult): string[] {
    const path = requestPath(result.url);
    if (!path) {
        return [];
    }
    const keys: string[] = [];
    for (const ep of endpoints) {
        const sameMethod = ep.method.toUpperCase() === (result.method || "").toUpperCase() || ep.method === "ALL";
        if (sameMethod && (path === ep.path || path.endsWith(ep.path))) {
            keys.push(endpointKey(ep.method, ep.path));
        }
    }
    return keys;
}

let batchOutcome = new Map<string, boolean>();

function noteRun(results: TestResult[], fresh: boolean) {
    if (fresh) {
        batchOutcome = new Map();
    }
    for (const result of results) {
        for (const key of endpointKeysForResult(result)) {
            batchOutcome.set(key, (batchOutcome.get(key) ?? true) && result.ok);
        }
    }
    for (const [key, ok] of batchOutcome) {
        if (ok) {
            testedKeys.add(key);
            failedKeys.delete(key);
        } else {
            failedKeys.add(key);
            testedKeys.delete(key);
        }
    }
    for (const ep of endpoints) {
        const outcome = batchOutcome.get(endpointKey(ep.method, ep.path));
        if (outcome === undefined) {
            continue;
        }
        if (outcome) {
            picked.delete(ep.id);
        } else {
            picked.add(ep.id);
        }
    }
    saveTested();
    renderEndpoints();
}

function matchingEndpoints(): Endpoint[] {
    const q = filterInput.value.trim().toLowerCase();
    return endpoints.filter((ep) => {
        const hay = (ep.method + " " + ep.path + " " + ep.summary + " " + ep.source).toLowerCase();
        return !q || hay.includes(q);
    });
}

function renderEndpoints() {
    const visible = matchingEndpoints();
    const untested = visible.filter((ep) => !isTested(ep) && !isFailed(ep));
    const failed = visible.filter((ep) => isFailed(ep));
    const tested = visible.filter((ep) => isTested(ep));
    untestedCount.textContent = String(untested.length);
    failedCount.textContent = String(failed.length);
    testedCount.textContent = String(tested.length);
    tabUntested.classList.toggle("is-on", listTab === "untested");
    tabFailed.classList.toggle("is-on", listTab === "failed");
    tabTested.classList.toggle("is-on", listTab === "tested");
    const items = listTab === "failed" ? failed : listTab === "tested" ? tested : untested;
    endpointList.replaceChildren();
    if (items.length === 0) {
        const empty = document.createElement("li");
        empty.className = "empty";
        empty.textContent = listTab === "tested" ? "还没有测试通过的接口" : listTab === "failed" ? "没有不通过的接口" : "这个列表是空的";
        endpointList.append(empty);
    } else {
        for (const ep of items) {
            endpointList.append(endpointItem(ep));
        }
    }
    syncSelectAll();
}

function endpointItem(ep: Endpoint): HTMLLIElement {
    const item = document.createElement("li");
    const box = document.createElement("input");
    box.type = "checkbox";
    box.checked = picked.has(ep.id);
    box.addEventListener("change", () => {
        if (box.checked) {
            picked.add(ep.id);
        } else {
            picked.delete(ep.id);
        }
        syncSelectAll();
    });
    const pick = document.createElement("label");
    pick.className = "pick";
    pick.append(box);
    const method = document.createElement("span");
    method.className = "method m-" + ep.method.toLowerCase();
    method.textContent = ep.method;
    const body = document.createElement("div");
    body.className = "ep-body";
    const path = document.createElement("div");
    path.className = "ep-path";
    const meta = document.createElement("div");
    meta.className = "ep-meta";
    const title = apiTitle(ep);
    if (title) {
        path.textContent = title;
        meta.textContent = ep.path;
        meta.title = ep.path + "\n" + ep.source + ":" + ep.line;
    } else {
        path.textContent = ep.path;
        meta.textContent = [ep.summary, sourceLabel(ep)].filter(Boolean).join(" · ");
        meta.title = ep.source + ":" + ep.line;
    }
    body.append(path, meta);
    item.append(pick, method, body);
    item.addEventListener("click", (event) => {
        if ((event.target as HTMLElement).closest("input, .pick")) {
            return;
        }
        void openEndpoint(ep);
    });
    return item;
}

function listedEndpoint(ep: Endpoint): boolean {
    if (listTab === "failed") {
        return isFailed(ep);
    }
    if (listTab === "tested") {
        return isTested(ep);
    }
    return !isTested(ep) && !isFailed(ep);
}

function visibleIds(): string[] {
    return matchingEndpoints().filter(listedEndpoint).map((ep) => ep.id);
}

function syncSelectAll() {
    const ids = visibleIds();
    selectAll.checked = ids.length > 0 && ids.every((id) => picked.has(id));
}

function apiTitle(ep: Endpoint): string {
    const name = ep.summary.trim();
    if (!name || /^[\w$]+\.[\w$]+$/.test(name)) {
        return "";
    }
    return name;
}

function sourceLabel(ep: Endpoint): string {
    const file = ep.source.split("/").pop() || ep.source;
    return file + ":" + ep.line;
}

function isBoundary(name: string, expectStatus = 0): boolean {
    const text = name.toLowerCase();
    if (text.includes("正常") || text.includes("自动登录")) {
        return false;
    }
    const words = ["边界", "缺少", "缺失", "必填", "非法", "无效", "未登录", "无 token", "无token", "不带token", "为空", "空值", "超长", "越界", "不存在", "格式", "异常", "过期", "重复", "未授权"];
    if (words.some((word) => text.includes(word))) {
        return true;
    }
    return expectStatus >= 400;
}

function renderCases() {
    const normal = cases.filter((tc) => !isBoundary(tc.name, tc.expectStatus));
    const boundary = cases.filter((tc) => isBoundary(tc.name, tc.expectStatus));
    caseNormalCount.textContent = String(normal.length);
    caseBoundaryCount.textContent = String(boundary.length);
    caseNormalTab.classList.toggle("is-on", caseTab === "normal");
    caseBoundaryTab.classList.toggle("is-on", caseTab === "boundary");
    const visible = caseTab === "boundary" ? boundary : normal;
    caseList.replaceChildren();
    if (cases.length === 0) {
        caseList.textContent = "勾选接口后生成用例";
        syncCaseSelect([]);
        return;
    }
    if (visible.length === 0) {
        caseList.textContent = caseTab === "boundary" ? "没有边界测试" : "没有正常测试";
        syncCaseSelect([]);
        return;
    }
    for (const tc of visible) {
        const row = document.createElement("div");
        row.className = "case";
        const box = document.createElement("input");
        box.type = "checkbox";
        box.checked = chosenCaseIds.has(tc.id);
        box.dataset.id = tc.id;
        box.addEventListener("change", () => {
            if (box.checked) {
                chosenCaseIds.add(tc.id);
            } else {
                chosenCaseIds.delete(tc.id);
            }
            syncCaseSelect(visible.map((item) => item.id));
        });
        const pick = document.createElement("label");
        pick.className = "pick";
        pick.append(box);
        const method = document.createElement("span");
        method.className = "method m-" + tc.method.toLowerCase();
        method.textContent = tc.method;
        const main = document.createElement("div");
        main.className = "case-main";
        const path = document.createElement("div");
        path.className = "case-path";
        path.textContent = tc.path;
        path.title = tc.path;
        const sub = document.createElement("div");
        sub.className = "sub";
        sub.textContent = tc.name + " · 期望 " + tc.expectStatus + (caseUsesToken(tc) ? " · 带 Token" : " · 不带 Token");
        main.append(path, sub);
        row.append(pick, method, main);
        row.addEventListener("click", (event) => {
            if ((event.target as HTMLElement).closest("input, .pick")) {
                return;
            }
            openCase(tc);
        });
        caseList.append(row);
    }
    syncCaseSelect(visible.map((item) => item.id));
}

function syncCaseSelect(ids: string[]) {
    selectCases.checked = ids.length > 0 && ids.every((id) => chosenCaseIds.has(id));
}

function renderResults(results: TestResult[]) {
    const normal = results.filter((item) => !isBoundary(item.name, item.expectStatus));
    const boundary = results.filter((item) => isBoundary(item.name, item.expectStatus));
    resultNormalCount.textContent = String(normal.length);
    resultBoundaryCount.textContent = String(boundary.length);
    resultNormalTab.classList.toggle("is-on", resultTab === "normal");
    resultBoundaryTab.classList.toggle("is-on", resultTab === "boundary");
    const visible = resultTab === "boundary" ? boundary : normal;
    resultList.replaceChildren();
    if (results.length === 0) {
        resultList.textContent = "发起测试后在这里看状态码和实际地址";
        return;
    }
    if (visible.length === 0) {
        resultList.textContent = resultTab === "boundary" ? "没有边界测试结果" : "没有正常测试结果";
        return;
    }
    for (const result of visible) {
        const row = document.createElement("div");
        row.className = "result " + (result.ok ? "ok" : "bad");
        const tag = document.createElement("span");
        tag.className = "tag";
        tag.textContent = (result.ok ? "通过" : "失败") + " " + result.status;
        const main = document.createElement("div");
        main.className = "result-main";
        const title = document.createElement("div");
        title.className = "case-path";
        title.textContent = result.name + " · " + result.durationMs + "ms";
        const url = document.createElement("div");
        url.className = "result-url";
        url.textContent = result.url;
        url.title = result.url;
        main.append(title, url);
        if (result.error || result.bodySnippet) {
            const sub = document.createElement("div");
            sub.className = "sub";
            sub.textContent = result.error || result.bodySnippet;
            main.append(sub);
        }
        row.append(tag, main);
        row.addEventListener("click", () => openResult(result));
        resultList.append(row);
    }
}

function caseUsesToken(tc: TestCase): boolean {
    if (!testToken.value.trim()) {
        return false;
    }
    const text = (tc.name + " " + tc.path).toLowerCase();
    const blocked = ["未登录", "无token", "无 token", "缺少token", "不带token", "未授权", "no token", "without token", "unauthorized", "/login", "/register", "/captcha", "/randomimage"];
    return !blocked.some((word) => text.includes(word));
}

function selectedCases(): TestCase[] {
    return cases.filter((tc) => chosenCaseIds.has(tc.id));
}

async function scan(dir: string) {
    setStatus("正在扫描…");
    const result = await ScanProject(dir);
    endpoints = result.endpoints ?? [];
    loadTested(result.root);
    picked.clear();
    endpoints.forEach((ep) => {
        if (!isTested(ep)) {
            picked.add(ep.id);
        }
    });
    projectPath.textContent = result.root;
    projectPath.title = result.root;
    renderEndpoints();
    const warn = (result.warnings ?? []).join("；");
    setStatus("扫描完成，" + endpoints.length + " 个接口" + (warn ? "。" + warn : ""));
}

pickButton.addEventListener("click", () => {
    void guard(pickButton, "选择中…", async () => {
        try {
            const dir = await SelectProject();
            if (!dir) {
                return;
            }
            if (settings) {
                settings.lastProject = dir;
            }
            await scan(dir);
        } catch (err) {
            setStatus(messageOf(err));
        }
    });
});

scanButton.addEventListener("click", () => {
    const dir = settings?.lastProject || projectPath.title;
    if (!dir) {
        setStatus("请先选择项目目录");
        return;
    }
    void guard(scanButton, "扫描中…", async () => {
        try {
            await scan(dir);
        } catch (err) {
            setStatus(messageOf(err));
        }
    });
});

filterInput.addEventListener("input", renderEndpoints);
caseNormalTab.addEventListener("click", () => {
    caseTab = "normal";
    renderCases();
});
caseBoundaryTab.addEventListener("click", () => {
    caseTab = "boundary";
    renderCases();
});
resultNormalTab.addEventListener("click", () => {
    resultTab = "normal";
    renderResults(shownResults);
});
resultBoundaryTab.addEventListener("click", () => {
    resultTab = "boundary";
    renderResults(shownResults);
});
selectCases.addEventListener("change", () => {
    const visible = cases.filter((tc) => isBoundary(tc.name, tc.expectStatus) === (caseTab === "boundary"));
    for (const tc of visible) {
        if (selectCases.checked) {
            chosenCaseIds.add(tc.id);
        } else {
            chosenCaseIds.delete(tc.id);
        }
    }
    renderCases();
});
tabUntested.addEventListener("click", () => {
    listTab = "untested";
    renderEndpoints();
});
tabFailed.addEventListener("click", () => {
    listTab = "failed";
    renderEndpoints();
});
tabTested.addEventListener("click", () => {
    listTab = "tested";
    renderEndpoints();
});
selectAll.addEventListener("change", () => {
    for (const id of visibleIds()) {
        if (selectAll.checked) {
            picked.add(id);
        } else {
            picked.delete(id);
        }
    }
    renderEndpoints();
});

modeLocal.addEventListener("click", () => setMode("local"));
modeCloud.addEventListener("click", () => setMode("cloud"));

const promptDialog = el("promptDialog");
const promptText = el("promptText") as HTMLTextAreaElement;
let defaultPrompt = "";

async function ensureDefaultPrompt() {
    if (!defaultPrompt) {
        defaultPrompt = await DefaultPrompt();
    }
    return defaultPrompt;
}

function closePrompt() {
    promptDialog.hidden = true;
}

genButton.addEventListener("click", () => {
    if (busy) {
        return;
    }
    const ids = endpoints.filter((ep) => picked.has(ep.id));
    if (ids.length === 0) {
        setStatus("请先勾选要生成用例的接口");
        return;
    }
    void guard(genButton, "打开中…", async () => {
        try {
            const fallback = await ensureDefaultPrompt();
            if (!promptText.value.trim()) {
                promptText.value = fallback;
            }
            promptDialog.hidden = false;
            promptText.focus();
        } catch (err) {
            setStatus(messageOf(err));
        }
    });
});

promptResetButton.addEventListener("click", () => {
    void guard(promptResetButton, "恢复中…", async () => {
        try {
            promptText.value = await ensureDefaultPrompt();
        } catch (err) {
            setStatus(messageOf(err));
        }
    });
});

el("promptCancel").addEventListener("click", closePrompt);
promptDialog.addEventListener("click", (event) => {
    if (event.target === promptDialog) {
        closePrompt();
    }
});

promptOkButton.addEventListener("click", () => {
    if (busy) {
        return;
    }
    closePrompt();
    void guard(genButton, "生成中…", async () => {
        stopButton.disabled = false;
        streamView.textContent = "";
        try {
            readFormIntoSettings();
            if (!settings) {
                setStatus("配置尚未加载");
                return;
            }
            await SaveSettings(settings);
            const ids = endpoints.filter((ep) => picked.has(ep.id)).map((ep) => ep.id);
            setStatus("正在生成用例…");
            cases = await GenerateTestCases(ids, promptText.value) ?? [];
            chosenCaseIds.clear();
            cases.forEach((tc) => chosenCaseIds.add(tc.id));
            renderCases();
            setStatus("已生成 " + cases.length + " 条用例");
        } catch (err) {
            setStatus(messageOf(err));
        }
    });
});

stopButton.addEventListener("click", () => {
    void guard(stopButton, "停止中…", async () => {
        try {
            await StopGenerate();
            setStatus("正在停止…");
        } catch (err) {
            setStatus(messageOf(err));
        }
    }, true);
});

runButton.addEventListener("click", () => {
    if (busy) {
        return;
    }
    readFormIntoSettings();
    const chosen = selectedCases();
    if (chosen.length === 0) {
        setStatus("请先生成并勾选用例");
        return;
    }
    void guard(runButton, "测试中…", async () => {
        try {
            const token = settings?.token ?? "";
            const account = {
                username: settings?.username ?? "",
                password: settings?.password ?? "",
                captcha: settings?.captcha ?? "",
            };
            shownResults = [];
            batchOutcome = new Map();
            resultList.textContent = account.username || account.password || account.captcha
                ? "正在登录，拿到 token 后逐条显示结果"
                : "正在逐条测试，每完成一条就显示结果";
            streaming = true;
            setStatus(account.username || account.password || account.captcha ? "正在登录…" : "正在逐条测试…");
            const output = await RunTestCases(settings?.testBaseURL ?? "", token, account, chosen);
            if (output.token) {
                testToken.value = output.token;
                if (settings) {
                    settings.token = output.token;
                }
            }
            const results = output.results ?? [];
            if (shownResults.length !== results.length) {
                publishResults(results, true);
            }
            noteRun(results, true);
            revealReport();
            const passed = results.filter((item) => item.ok).length;
            const usedToken = output.token || token;
            const tokenNote = usedToken ? "" : "。未登录且未填写 Token";
            setStatus("测试完成，" + passed + "/" + results.length + " 通过" + tokenNote);
        } catch (err) {
            setStatus(messageOf(err));
        } finally {
            streaming = false;
        }
    });
});

reportButton.addEventListener("click", () => {
    if (shownResults.length === 0) {
        setStatus("请先发起测试");
        return;
    }
    openReportPicker();
});

const detailDialog = el("detailDialog");
const detailTitle = el("detailTitle");
const detailBody = el("detailBody");
const detailActions = el("detailActions");
let shownResults: TestResult[] = [];
let streaming = false;

function publishResults(next: TestResult[], replace: boolean) {
    shownResults = replace ? next : [...next, ...shownResults];
    renderResults(shownResults);
}

function revealReport() {
    if (shownResults.length === 0) {
        return;
    }
    reportButton.hidden = false;
}

function openReportPicker() {
    const passed = shownResults.filter((item) => item.ok).length;
    const failed = shownResults.length - passed;
    openShell("生成测试报告");
    detailDialog.querySelector(".dialog-card")?.classList.add("report-pick");
    const hint = document.createElement("p");
    hint.className = "help-text";
    hint.textContent = "选择要写入报告的结果。";
    const choices = document.createElement("div");
    choices.className = "report-choices";
    choices.append(
        reportScopeButton("全部", shownResults.length, shownResults),
        reportScopeButton("成功", passed, shownResults.filter((item) => item.ok)),
        reportScopeButton("失败", failed, shownResults.filter((item) => !item.ok)),
    );
    detailBody.append(hint, choices);
    detailActions.append(actionButton("取消", false, closeDetail));
}

function reportScopeButton(label: string, count: number, results: TestResult[]): HTMLButtonElement {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "report-choice";
    button.disabled = count === 0;
    const name = document.createElement("b");
    name.textContent = label;
    const meta = document.createElement("span");
    meta.textContent = count + " 条";
    button.append(name, meta);
    button.addEventListener("click", () => {
        openReport(buildReport(results, label));
        setStatus("测试报告已生成，" + label + " " + results.length + " 条");
    });
    return button;
}

function buildReport(results: TestResult[], scope: string): string {
    const passed = results.filter((item) => item.ok).length;
    const lines = [
        "# 测试报告",
        "",
        "- 项目：" + (projectPath.title || projectPath.textContent || "—"),
        "- 被测服务：" + (testBase.value.trim() || "—"),
        "- 时间：" + new Date().toLocaleString("zh-CN"),
        "- 范围：" + scope,
        "- 结果：" + passed + " / " + results.length + " 通过",
        "",
    ];
    results.forEach((result, index) => {
        const headers = result.requestHeaders ?? {};
        const headerText = Object.keys(headers).length === 0
            ? "无"
            : Object.entries(headers).map(([key, value]) => "- " + key + ": " + (value ?? "")).join("\n");
        lines.push("## " + (index + 1) + ". " + (result.name || result.url || "未命名"));
        lines.push("");
        lines.push("- 结论：" + (result.ok ? "通过" : "失败"));
        lines.push("- 方法：" + (result.method || "—"));
        lines.push("- 地址：" + (result.url || "—"));
        lines.push("- 期望状态：" + String(result.expectStatus || "2xx"));
        lines.push("- 实际状态：" + String(result.status || "—"));
        lines.push("- 耗时：" + result.durationMs + " ms");
        if (result.error) {
            lines.push("- 说明：" + result.error);
        }
        lines.push("");
        lines.push("### 请求头");
        lines.push("");
        lines.push(headerText);
        lines.push("");
        lines.push("### 请求参数");
        lines.push("");
        lines.push(codeBlock(result.requestBody));
        lines.push("");
        lines.push("### 响应");
        lines.push("");
        lines.push(codeBlock(result.responseBody || result.bodySnippet));
        lines.push("");
    });
    return lines.join("\n");
}

function codeBlock(text: string): string {
    return "```\n" + (text?.trim() ? text : "无") + "\n```";
}

function renderReport(markdown: string): HTMLElement {
    const root = document.createElement("div");
    root.className = "report";
    const lines = markdown.split("\n");
    let list: HTMLUListElement | null = null;
    const closeList = () => {
        list = null;
    };
    for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        if (line.startsWith("```")) {
            closeList();
            const body: string[] = [];
            i++;
            while (i < lines.length && !lines[i].startsWith("```")) {
                body.push(lines[i]);
                i++;
            }
            root.append(reportBlock(body.join("\n")));
            continue;
        }
        const level = line.startsWith("### ") ? 3 : line.startsWith("## ") ? 2 : line.startsWith("# ") ? 1 : 0;
        if (level > 0) {
            closeList();
            const heading = document.createElement(level === 1 ? "h2" : level === 2 ? "h3" : "h4");
            heading.textContent = line.replace(/^#{1,3} /, "");
            root.append(heading);
            continue;
        }
        if (line.startsWith("- ")) {
            if (!list) {
                list = document.createElement("ul");
                root.append(list);
            }
            const item = document.createElement("li");
            const text = line.slice(2);
            item.textContent = text;
            if (text.includes("失败")) {
                item.className = "bad";
            } else if (text.includes("通过")) {
                item.className = "ok";
            }
            list.append(item);
            continue;
        }
        if (line.trim()) {
            closeList();
            const paragraph = document.createElement("p");
            paragraph.textContent = line;
            root.append(paragraph);
        } else {
            closeList();
        }
    }
    return root;
}

function reportBlock(text: string): HTMLElement {
    const pre = document.createElement("pre");
    pre.className = "report-block";
    const raw = text.trim();
    if (!raw || raw === "无") {
        pre.textContent = "无";
        return pre;
    }
    try {
        pre.textContent = JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
        pre.textContent = raw;
    }
    return pre;
}

function openReport(markdown: string) {
    openShell("测试报告");
    detailBody.append(renderReport(markdown));
    detailActions.append(
        actionButton("关闭", false, closeDetail),
        actionButton("保存", true, async () => {
            try {
                const path = await SaveReport(markdown);
                if (!path) {
                    setStatus("已取消保存");
                    return;
                }
                setStatus("报告已保存到 " + path);
            } catch (err) {
                setStatus(messageOf(err));
            }
        }, "保存中…"),
    );
}

function openHelp() {
    openShell("使用说明");
    const sections: Array<[string, string]> = [
        ["1. 扫描接口", "选择项目目录后点扫描。左侧分为未测试、不通过和已测试，全选只作用于当前标签页。不通过用来复测，默认勾选。接口名称来自 @Operation 或方法注释，点一行可以看附近源码。"],
        ["2. 连接模型", "本地或云端都走 OpenAI 兼容接口。模型 Key 只用来调用模型，不会发给被测服务。"],
        ["3. 被测服务", "填写服务根地址，例如 http://127.0.0.1:8080/auris，上下文路径会保留。用户名、手机号、密码、验证码留空的字段不会发送。手机号会同时作为 phone。"],
        ["4. 生成用例", "勾选接口后生成用例，可以先改系统提示词。用例分成正常测试（完整合规参数）和边界测试（缺少、非法或未登录）。全选只作用于当前这一类。点开一条可以修改，也可以只调用这一条。"],
        ["5. 发起测试", "有账号时会先登录并取 token，随后每完成一条就显示一条结果。登录、注册、验证码，以及名称里写了未登录或无 token 的用例不会带 Token。点结果可以看请求和响应。"],
        ["6. 测试报告", "整批测试结束后出现生成测试报告，可查看并保存为 Markdown。"],
        ["7. 更新", "更新中心检查 GitHub Releases。下载时显示进度。确认后程序会退出，静默安装到当前程序所在目录，完成后自动打开。桌面只保留一个快捷方式。"],
    ];
    for (const [title, text] of sections) {
        const head = document.createElement("div");
        head.className = "section-title";
        head.textContent = title;
        const paragraph = document.createElement("p");
        paragraph.className = "help-text";
        paragraph.textContent = text;
        detailBody.append(head, paragraph);
    }
    detailActions.append(actionButton("关闭", false, closeDetail));
}

el("help").addEventListener("click", openHelp);

function openUpdate() {
    openShell("更新中心");
    detailDialog.querySelector(".dialog-card")?.classList.add("update-card");
    const status = document.createElement("p");
    status.className = "help-text";
    status.textContent = "当前版本 " + "…";
    const notes = document.createElement("pre");
    notes.className = "snippet";
    notes.hidden = true;
    const progress = document.createElement("div");
    progress.className = "update-progress";
    progress.hidden = true;
    const progressBar = document.createElement("div");
    progress.append(progressBar);
    updateStatus = status;
    updateProgressBar = progressBar;
    const logTitle = document.createElement("div");
    logTitle.className = "section-title";
    logTitle.textContent = "日志";
    const log = document.createElement("pre");
    log.className = "snippet update-log";
    updateLog = log;
    detailBody.append(status, progress, notes, logTitle, log);
    const check = actionButton("检查更新", true, async () => {
        status.textContent = "正在检查 GitHub Releases…";
        notes.hidden = true;
        install.hidden = true;
        try {
            const info = await CheckUpdate();
            showUpdate(info);
        } catch (err) {
            status.textContent = messageOf(err);
        }
    }, "检查中…");
    const install = actionButton("下载并安装", true, async () => {
        status.textContent = "正在下载 0%";
        if (updateProgressBar) {
            updateProgressBar.style.width = "0%";
            const box = updateProgressBar.parentElement;
            if (box) {
                box.hidden = false;
            }
        }
        try {
            await InstallUpdate();
            status.textContent = "正在静默安装到当前程序目录。本程序会退出，安装完成后自动打开。";
            install.hidden = true;
        } catch (err) {
            status.textContent = messageOf(err);
        }
    }, "下载中…");
    install.hidden = true;
    const showUpdate = (info: UpdateInfo) => {
        if (!info.available) {
            status.textContent = "当前版本 " + info.current + "，已是最新。";
            return;
        }
        status.textContent = "当前 " + info.current + "，可更新到 " + info.latest + (info.name ? "（" + info.name + "）" : "");
        notes.hidden = !info.notes;
        notes.textContent = info.notes || "";
        install.hidden = false;
    };
    detailActions.append(actionButton("关闭", false, closeDetail), check, install);
    check.disabled = true;
    void CheckUpdate().then(showUpdate).catch((err) => {
        status.textContent = messageOf(err);
    }).finally(() => {
        check.disabled = false;
    });
}

el("update").addEventListener("click", openUpdate);

let updateLog: HTMLPreElement | null = null;
let updateStatus: HTMLElement | null = null;
let updateProgressBar: HTMLElement | null = null;

function appendUpdateLog(line: string) {
    if (!updateLog || !line) {
        return;
    }
    updateLog.textContent += (updateLog.textContent ? "\n" : "") + line;
    updateLog.scrollTop = updateLog.scrollHeight;
}

function showDownloadProgress(raw: string) {
    const [pct, written, total] = raw.split("|");
    const value = Math.max(0, Math.min(100, Number(pct) || 0));
    if (updateStatus) {
        updateStatus.textContent = "正在下载 " + value + "%（" + (written || "0 B") + " / " + (total || "未知") + "）";
    }
    if (updateProgressBar) {
        updateProgressBar.style.width = value + "%";
        const box = updateProgressBar.parentElement;
        if (box) {
            box.hidden = false;
        }
    }
}

function closeDetail() {
    updateLog = null;
    updateStatus = null;
    updateProgressBar = null;
    detailDialog.hidden = true;
}

function openShell(title: string) {
    detailDialog.querySelector(".dialog-card")?.classList.remove("update-card", "report-pick");
    detailTitle.textContent = title;
    detailBody.replaceChildren();
    detailActions.replaceChildren();
    detailDialog.hidden = false;
}

function actionButton(label: string, primary: boolean, onClick: () => void | Promise<void>, loadingText?: string): HTMLButtonElement {
    const button = document.createElement("button");
    button.type = "button";
    button.textContent = label;
    if (primary) {
        button.className = "primary";
    }
    button.addEventListener("click", () => {
        if (!loadingText) {
            void onClick();
            return;
        }
        void guard(button, loadingText, async () => {
            const siblings = [...detailActions.querySelectorAll("button")].filter((item) => item !== button);
            siblings.forEach((item) => {
                item.disabled = true;
            });
            try {
                await onClick();
            } finally {
                siblings.forEach((item) => {
                    item.disabled = false;
                });
            }
        });
    });
    return button;
}

function line(name: string, value: string) {
    const row = document.createElement("div");
    row.className = "kv";
    const key = document.createElement("b");
    key.textContent = name;
    const val = document.createElement("span");
    val.textContent = value || "—";
    row.append(key, val);
    detailBody.append(row);
}

function block(title: string, text: string) {
    const head = document.createElement("div");
    head.className = "section-title";
    head.textContent = title;
    const pre = document.createElement("pre");
    pre.className = "snippet";
    pre.textContent = text || "—";
    detailBody.append(head, pre);
}

function field(label: string, value: string, multiline: boolean): HTMLInputElement | HTMLTextAreaElement {
    const wrap = document.createElement("label");
    wrap.textContent = label;
    const input = document.createElement(multiline ? "textarea" : "input");
    input.value = value;
    if (!multiline) {
        (input as HTMLInputElement).spellcheck = false;
    }
    wrap.append(input);
    detailBody.append(wrap);
    return input;
}

async function openEndpoint(ep: Endpoint) {
    openShell(ep.method + " " + ep.path);
    detailActions.append(actionButton("关闭", false, closeDetail));
    line("说明", ep.summary);
    line("来源", ep.source + ":" + ep.line);
    line("类型", ep.kind);
    try {
        const doc = await DescribeEndpoint(ep.id);
        block("源码", doc.detail);
    } catch (err) {
        block("源码", messageOf(err));
    }
}

function openCase(tc: TestCase) {
    openShell(tc.name || "测试用例");
    const name = field("名称", tc.name, false);
    const method = field("方法", tc.method, false);
    const path = field("路径", tc.path, false);
    const expect = field("期望状态码", String(tc.expectStatus || 200), false);
    const headers = field("请求头 JSON", JSON.stringify(tc.headers ?? {}, null, 2), true);
    const body = field("请求参数", tc.body, true);
    const apply = (): boolean => {
        let parsed: Record<string, string> = {};
        const raw = headers.value.trim();
        if (raw) {
            try {
                const value = JSON.parse(raw) as Record<string, unknown>;
                if (!value || Array.isArray(value) || typeof value !== "object") {
                    throw new Error("请求头需要是 JSON 对象");
                }
                for (const [key, item] of Object.entries(value)) {
                    parsed[key] = String(item);
                }
            } catch (err) {
                setStatus(messageOf(err));
                return false;
            }
        }
        tc.name = name.value.trim();
        tc.method = method.value.trim().toUpperCase() || "GET";
        tc.path = path.value.trim();
        const code = Number(expect.value.trim());
        tc.expectStatus = Number.isFinite(code) ? code : 200;
        tc.headers = parsed;
        tc.body = body.value;
        renderCases();
        return true;
    };
    detailActions.append(
        actionButton("关闭", false, closeDetail),
        actionButton("保存", false, () => {
            if (apply()) {
                setStatus("已保存用例");
            }
        }),
        actionButton("调用", true, async () => {
            if (apply()) {
                await runOneCase(tc);
            }
        }, "调用中…"),
    );
}

function openResult(result: TestResult) {
    openShell((result.ok ? "通过" : "失败") + " · " + (result.name || result.url));
    line("方法", result.method);
    line("地址", result.url);
    line("期望", String(result.expectStatus || "2xx"));
    line("状态", String(result.status) + " · " + result.durationMs + "ms");
    if (result.error) {
        line("结果", result.error);
    }
    const headers = result.requestHeaders ?? {};
    const headerText = Object.keys(headers).length === 0
        ? ""
        : Object.entries(headers).map(([key, value]) => key + ": " + value).join("\n");
    block("请求头", headerText);
    block("请求参数", result.requestBody);
    block("响应", result.responseBody || result.bodySnippet);
    detailActions.append(actionButton("关闭", false, closeDetail));
}

async function runOneCase(tc: TestCase) {
    try {
        readFormIntoSettings();
        const token = settings?.token ?? "";
        const account = {
            username: settings?.username ?? "",
            password: settings?.password ?? "",
            captcha: settings?.captcha ?? "",
        };
        setStatus("正在调用这条用例…");
        const output = await RunTestCases(settings?.testBaseURL ?? "", token, account, [tc]);
        if (output.token) {
            testToken.value = output.token;
            if (settings) {
                settings.token = output.token;
            }
        }
        const results = output.results ?? [];
        noteRun(results, true);
        publishResults(results, false);
        if (results[0]) {
            openResult(results[0]);
        }
        setStatus(results[0]?.ok ? "这条用例通过" : "这条用例未通过");
    } catch (err) {
        setStatus(messageOf(err));
    }
}

detailDialog.addEventListener("click", (event) => {
    if (event.target === detailDialog) {
        closeDetail();
    }
});

function acceptLiveResult(result: TestResult) {
    shownResults = [...shownResults, result];
    renderResults(shownResults);
    resultList.scrollTop = resultList.scrollHeight;
    noteRun([result], false);
    const passed = shownResults.filter((item) => item.ok).length;
    setStatus("已完成 " + shownResults.length + " 条，" + passed + " 通过");
}

Events.On("test:result", (ev) => {
    if (!streaming || !ev.data) {
        return;
    }
    acceptLiveResult(ev.data);
});

Events.On("test:token", (ev) => {
    const value = String(ev.data ?? "").trim();
    if (!value) {
        return;
    }
    testToken.value = value;
    if (settings) {
        settings.token = value;
    }
});

Events.On("update:log", (ev) => {
    appendUpdateLog(String(ev.data ?? ""));
});

Events.On("update:progress", (ev) => {
    showDownloadProgress(String(ev.data ?? ""));
});

Events.On("ai:delta", (ev) => {
    streamView.textContent += String(ev.data ?? "");
    streamView.scrollTop = streamView.scrollHeight;
});

async function boot() {
    try {
        settings = await GetSettings();
        mode = settings.mode === "cloud" ? "cloud" : "local";
        testBase.value = settings.testBaseURL;
        testToken.value = settings.token ?? "";
        usernameInput.value = settings.username ?? "";
        passwordInput.value = settings.password ?? "";
        captchaInput.value = settings.captcha ?? "";
        showProvider();
        if (settings.lastProject) {
            projectPath.textContent = settings.lastProject;
            projectPath.title = settings.lastProject;
            setStatus("已恢复上次项目，可重新扫描");
        }
    } catch (err) {
        settings = {
            mode: "local",
            local: {baseURL: "http://127.0.0.1:11434/v1", apiKey: "", model: "qwen2.5-coder"},
            cloud: {baseURL: "https://api.openai.com/v1", apiKey: "", model: "gpt-4o-mini"},
            testBaseURL: "http://127.0.0.1:8080",
            token: "",
            username: "",
            password: "",
            captcha: "",
            lastProject: "",
        };
        mode = "local";
        testBase.value = settings.testBaseURL;
        testToken.value = "";
        showProvider();
        setStatus("等待应用后端。" + messageOf(err));
    }
}

async function syncFrame() {
    try {
        document.body.classList.toggle("is-maximised", await Window.IsMaximised());
    } catch {
        document.body.classList.remove("is-maximised");
    }
}

el("winMin").addEventListener("click", () => {
    void Window.Minimise();
});
el("winMax").addEventListener("click", async () => {
    await Window.ToggleMaximise();
    await syncFrame();
});
el("winClose").addEventListener("click", () => {
    void Window.Close();
});
el("titlebar")?.addEventListener("dblclick", (event) => {
    const target = event.target as HTMLElement;
    if (target.closest("button, input, a, label")) {
        return;
    }
    void Window.ToggleMaximise().then(syncFrame);
});
window.addEventListener("resize", () => {
    void syncFrame();
});

renderCases();
renderResults([]);
void syncFrame();
void boot();
