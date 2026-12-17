type View = "inventory" | "loans" | "members";
type Status = "Available" | "On loan" | "Overdue" | "Returned";

interface Equipment {
  id: number;
  name: string;
  category: string;
  tag: string;
  status: Exclude<Status, "Returned">;
}

interface Member {
  id: number;
  name: string;
  email: string;
  openLoans: number;
}

interface Loan {
  id: number;
  asset: string;
  tag: string;
  member: string;
  checkedOutOn: string;
  dueOn: string;
  returnedOn: string;
  status: Exclude<Status, "Available">;
}

interface Desk {
  today: string;
  equipment: Equipment[];
  members: Member[];
  loans: Loan[];
}

function element<E extends HTMLElement>(id: string): E {
  const match = document.getElementById(id);
  if (!match) throw new Error(`Missing element: ${id}`);
  return match as E;
}

function node<K extends keyof HTMLElementTagNameMap>(
  tag: K, content = "", className = "",
): HTMLElementTagNameMap[K] {
  const result = document.createElement(tag);
  result.textContent = content;
  result.className = className;
  return result;
}

const home = element("home");
const deskDate = element<HTMLTimeElement>("desk-date");
const homeError = element("home-error");
const homeRetry = element<HTMLButtonElement>("home-retry");
const register = element("register");
const title = element<HTMLHeadingElement>("page-title");
const primary = element<HTMLButtonElement>("primary");
const notice = element("notice");
const metrics = element("metrics");
const count = element("count");
const head = element("table-head");
const body = element("table-body");
const search = element<HTMLInputElement>("search");
const filter = element<HTMLSelectElement>("filter");
const dialog = element<HTMLDialogElement>("dialog");
const form = element<HTMLFormElement>("form");
const fields = element("fields");
const formError = element("form-error");
const submit = element<HTMLButtonElement>("submit");
const cancel = element<HTMLButtonElement>("cancel");
const close = element<HTMLButtonElement>("close");

const views = {
  inventory: {
    title: "Inventory", search: "Search equipment",
    action: "Add equipment",
    columns: ["Equipment", "Asset tag", "Category", "Status", "Actions"],
    filters: ["Available", "On loan", "Overdue"],
  },
  loans: {
    title: "Loans", search: "Search loans",
    action: "New checkout",
    columns: ["Equipment", "Member", "Checked out", "Due", "Returned", "Status", "Actions"],
    filters: ["On loan", "Overdue", "Returned"],
  },
  members: {
    title: "Members", search: "Search members",
    action: "Add member",
    columns: ["Name", "Email", "Open loans", "Actions"],
    filters: [],
  },
};

let state: Desk | undefined;
let view: View = "inventory";
let loadFailed = false;
let busy = false;
let save: ((data: FormData) => Promise<void>) | undefined;

/** Send JSON to the local API and leave response validation to the caller. */
async function request(path: string, method = "GET", data?: object): Promise<unknown> {
  const response = await fetch(path, {
    method,
    headers: data ? { "Content-Type": "application/json" } : undefined,
    body: data ? JSON.stringify(data) : undefined,
  });
  const result: unknown = await response.json().catch(() => undefined);
  if (!response.ok) {
    const message = isRecord(result) && typeof result.error === "string" ? result.error : undefined;
    throw new Error(message ?? `Request failed (${response.status}).`);
  }
  return result;
}

/** Narrow an API value before checking its fields. */
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

/** Accept calendar dates that can be formatted without changing the day. */
function isDay(value: unknown): value is string {
  if (typeof value !== "string" || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(value);
  return Number.isFinite(date.getTime()) && date.toISOString().startsWith(value);
}

/** Check that the dashboard and registers can read a complete snapshot from the API. */
function isDesk(data: unknown): data is Desk {
  return isRecord(data) && isDay(data.today) &&
    Array.isArray(data.equipment) && data.equipment.every(item =>
      isRecord(item) && Number.isSafeInteger(item.id) && typeof item.name === "string" &&
      typeof item.category === "string" && typeof item.tag === "string" &&
      (item.status === "Available" || item.status === "On loan" || item.status === "Overdue")) &&
    Array.isArray(data.members) && data.members.every(person =>
      isRecord(person) && Number.isSafeInteger(person.id) && typeof person.name === "string" &&
      typeof person.email === "string" && Number.isSafeInteger(person.openLoans)) &&
    Array.isArray(data.loans) && data.loans.every(loan =>
      isRecord(loan) && Number.isSafeInteger(loan.id) && typeof loan.asset === "string" &&
      typeof loan.tag === "string" && typeof loan.member === "string" &&
      isDay(loan.checkedOutOn) && isDay(loan.dueOn) &&
      (loan.returnedOn === "" || isDay(loan.returnedOn)) &&
      (loan.status === "On loan" || loan.status === "Overdue" || loan.status === "Returned"));
}

function showNotice(message = "", error = false): void {
  notice.textContent = message;
  notice.classList.toggle("error", error);
  notice.hidden = !message;
}

/** Keep each dashboard link in sync with the corresponding unfiltered register. */
function renderDashboard(desk: Desk | undefined): void {
  homeError.hidden = !loadFailed;
  if (!desk) {
    deskDate.removeAttribute("datetime");
    deskDate.textContent = "";
    for (const name of Object.keys(views)) {
      element(`${name}-total`).textContent = "—";
      element(`${name}-summary`).textContent = "";
    }
    return;
  }

  deskDate.dateTime = desk.today;
  deskDate.textContent = displayDate(desk.today, true);
  const available = desk.equipment.filter(item => item.status === "Available").length;
  const open = desk.loans.filter(loan => loan.status !== "Returned").length;
  const overdue = desk.loans.filter(loan => loan.status === "Overdue").length;
  const borrowing = desk.members.filter(person => person.openLoans > 0).length;
  element("inventory-total").textContent = String(desk.equipment.length);
  element("inventory-summary").textContent = `${available} available`;
  element("loans-total").textContent = String(desk.loans.length);
  element("loans-summary").textContent = open ? `${open} open · ${overdue} overdue` : "None open";
  element("members-total").textContent = String(desk.members.length);
  element("members-summary").textContent = `${borrowing} borrowing`;
}

/** Counts reloads so a slow, older response cannot overwrite a newer one. */
let latestRefresh = 0;
/** The newest reload, which superseded reloads settle with instead of their own result. */
let newestRefresh: Promise<void> = Promise.resolve();

/** Refresh the dashboard and registers, settling with the outcome of the newest reload. */
function refresh(): Promise<void> {
  const current = ++latestRefresh;
  // loadDesk pauses at its first await, so this assignment always precedes any superseded check.
  newestRefresh = loadDesk(current);
  return newestRefresh;
}

/** Apply one /api/desk response unless a newer reload has started, clearing stale data on failure. */
async function loadDesk(current: number): Promise<void> {
  homeRetry.disabled = true;
  try {
    const loaded = await request("/api/desk");
    if (current !== latestRefresh) return newestRefresh;
    if (!isDesk(loaded)) throw new Error("Unexpected response from the server.");
    state = loaded;
    inventoryFilters(state.equipment);
    loadFailed = false;
  } catch (error) {
    // A newer reload owns the view; settle with its result instead.
    if (current !== latestRefresh) return newestRefresh;
    state = undefined;
    loadFailed = true;
    showNotice(`Could not load the lending desk. ${errorMessage(error)}`, true);
    throw error;
  } finally {
    if (current === latestRefresh) {
      homeRetry.disabled = false;
      renderDashboard(state);
      render();
    }
  }
}

function button(label: string, action: () => void): HTMLButtonElement {
  const result = node("button", label, "button");
  result.type = "button";
  result.addEventListener("click", action);
  return result;
}

function actions(...buttons: HTMLButtonElement[]): HTMLTableCellElement {
  const cell = node("td");
  const group = node("div", "", "actions");
  group.append(...buttons);
  cell.append(group);
  return cell;
}

function statusCell(status: Status): HTMLTableCellElement {
  const cell = node("td");
  cell.append(node("span", status, `badge ${status.toLowerCase().replace(" ", "-")}`));
  return cell;
}

function row(...cells: HTMLTableCellElement[]): HTMLTableRowElement {
  const result = node("tr");
  result.append(...cells);
  return result;
}

/** Format a calendar date without a time zone shift, including the weekday on the dashboard. */
function displayDate(day: string, includeWeekday = false): string {
  if (!day) return "—";
  return new Intl.DateTimeFormat("en", {
    weekday: includeWeekday ? "long" : undefined,
    day: "numeric", month: "short", year: "numeric", timeZone: "UTC",
  }).format(new Date(`${day}T00:00:00Z`));
}

function matching(fields: (string | number)[], status?: Status): boolean {
  const query = search.value.trim().toLowerCase();
  return (!filter.value || filter.value === status) &&
    fields.some(field => String(field).toLowerCase().includes(query));
}

function inventoryRows(items: Equipment[]): HTMLTableRowElement[] {
  return items.filter(item => matching([item.name, item.tag, item.category], item.status)).map(item => {
    const buttons = [button("Edit", () => editAsset(item))];
    if (item.status === "Available") buttons.unshift(button("Check out", () => checkout(item.id)));
    return row(node("td", item.name, "primary-cell"), node("td", item.tag, "mono"),
      node("td", item.category), statusCell(item.status), actions(...buttons));
  });
}

/** Show the asset tag alongside the name to distinguish loans of identical equipment. */
function loanRows(loans: Loan[]): HTMLTableRowElement[] {
  return loans.filter(loan => matching([loan.asset, loan.tag, loan.member], loan.status)).map(loan => {
    const equipment = node("td", loan.asset, "primary-cell");
    equipment.append(node("small", loan.tag));
    const returnButton = button("Return", () => returnLoan(loan));
    return row(equipment, node("td", loan.member),
      node("td", displayDate(loan.checkedOutOn), "mono"), node("td", displayDate(loan.dueOn), "mono"),
      node("td", displayDate(loan.returnedOn), "mono"), statusCell(loan.status),
      actions(...(loan.status === "Returned" ? [] : [returnButton])));
  });
}

function memberRows(members: Member[]): HTMLTableRowElement[] {
  return members.filter(person => matching([person.name, person.email])).map(person =>
    row(node("td", person.name, "primary-cell"), node("td", person.email),
      node("td", String(person.openLoans)), actions(button("Edit", () => editMember(person)))));
}

/** Build inventory filters whose counts use the same mutually exclusive statuses as the rows. */
function inventoryFilters(items: Equipment[]): void {
  const options = ["", ...views.inventory.filters];
  metrics.replaceChildren(...options.map(status => {
    const total = status ? items.filter(item => item.status === status).length : items.length;
    const control = button(status || "All", () => {
      filter.value = status;
      render();
    });
    control.value = status;
    control.append(node("span", String(total)));
    return control;
  }));
}

/** Explain what blocks a new checkout, or return an empty string when ready. */
function checkoutBlocker(desk: Desk): string {
  if (!desk.members.length && !desk.equipment.length) return "Add equipment and a member to start lending.";
  if (!desk.members.length) return "Add a member before checking out equipment.";
  if (!desk.equipment.length) return "Add an item to Inventory to start lending.";
  if (!desk.equipment.some(item => item.status === "Available")) return "Return an item or add equipment to start a new checkout.";
  return "";
}

/** Describe the register's current state and the next available action when no rows are visible. */
function emptyMessage(checkoutHint: string): [string, string] {
  if (loadFailed) return ["Unable to load records", "Select Retry to reconnect."];
  if (!state) return ["Loading…", ""];
  if (search.value.trim() || filter.value) {
    return ["No matching records", filter.value ? "Try a different status or clear the filter." : "Try a different search."];
  }
  switch (view) {
    case "inventory": return ["No equipment yet", "Add your first item with its category and asset tag."];
    case "members": return ["No members yet", "Add a member with their name and email address."];
    case "loans": return ["No loans yet", checkoutHint || "Select New checkout to lend an item to a member."];
  }
}

/** Update the visible register, explain empty results and label cells for narrow screens. */
function render(): void {
  if (!home.hidden) return;
  const config = views[view];
  title.textContent = config.title;
  primary.classList.toggle("add", !loadFailed);
  primary.textContent = loadFailed ? "Retry" : config.action;
  const checkoutHint = state && view === "loans" ? checkoutBlocker(state) : "";
  primary.disabled = !loadFailed && (!state || !!checkoutHint);
  primary.title = checkoutHint;
  search.placeholder = config.search;

  metrics.hidden = !state || view !== "inventory";
  if (!metrics.hidden) {
    for (const control of metrics.querySelectorAll("button")) {
      control.setAttribute("aria-pressed", String(control.value === filter.value));
    }
  }

  const header = node("tr");
  for (const column of config.columns) {
    const cell = node("th", column);
    cell.scope = "col";
    header.append(cell);
  }
  head.replaceChildren(header);
  const rows = state ? {
    inventory: () => inventoryRows(state!.equipment),
    loans: () => loanRows(state!.loans),
    members: () => memberRows(state!.members),
  }[view]() : [];
  for (const record of rows) {
    for (const [index, cell] of Array.from(record.cells).entries()) {
      cell.dataset.label = config.columns[index];
    }
  }
  count.textContent = state ? `${rows.length} ${rows.length === 1 ? "record" : "records"}` : "";
  if (!rows.length) {
    const [heading, hint] = emptyMessage(checkoutHint);
    const empty = node("td", "", "empty");
    empty.colSpan = config.columns.length;
    empty.append(node("strong", heading));
    if (hint) empty.append(node("span", hint));
    rows.push(row(empty));
  }
  body.replaceChildren(...rows);
}

/** Select the current navigation link and show the dashboard for empty or unknown routes. */
function navigate(): void {
  const hash = location.hash.slice(1);
  const isRegister = hash === "inventory" || hash === "loans" || hash === "members";
  home.hidden = isRegister;
  register.hidden = !isRegister;
  for (const link of document.querySelectorAll<HTMLAnchorElement>("nav [data-view]")) {
    if (link.dataset.view === (isRegister ? hash : "home")) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  if (!isRegister) {
    document.title = "Lending Desk";
    return;
  }
  view = hash;
  document.title = `${views[view].title} · Lending Desk`;
  if (!loadFailed && !notice.classList.contains("error")) showNotice();
  search.value = "";
  filter.replaceChildren(new Option("All statuses", ""), ...views[view].filters.map(value => new Option(value, value)));
  filter.hidden = view !== "loans";
  render();
}

function input(label: string, name: string, value: string, maxLength: number, type = "text"): HTMLLabelElement {
  const field = node("label", label);
  const control = node("input");
  control.name = name;
  control.type = type;
  control.value = value;
  control.required = true;
  control.maxLength = maxLength;
  field.append(control);
  return field;
}

function select<T extends { id: number }>(
  label: string, name: string, items: T[], describe: (item: T) => string, selected?: number,
): HTMLLabelElement {
  const field = node("label", label);
  const control = node("select");
  control.name = name;
  control.required = true;
  control.append(new Option(`Select ${label.toLowerCase()}`, ""),
    ...items.map(item => new Option(describe(item), String(item.id))));
  control.value = selected === undefined ? "" : String(selected);
  field.append(control);
  return field;
}

function openDialog(
  heading: string, content: HTMLElement[], label: string,
  action: (data: FormData) => Promise<void>, danger = false,
): void {
  element("dialog-title").textContent = heading;
  fields.replaceChildren(...content);
  fields.querySelector("input, select, button")?.setAttribute("autofocus", "");
  submit.textContent = label;
  submit.classList.toggle("primary", !danger);
  submit.classList.toggle("danger", danger);
  formError.hidden = true;
  save = action;
  if (!dialog.open) dialog.showModal();
  else fields.querySelector<HTMLElement>("[autofocus]")?.focus();
}

async function change(path: string, method: string, message: string, data?: object): Promise<void> {
  await request(path, method, data);
  showNotice(message);
  try {
    await refresh();
  } catch {
    showNotice(`${message} The view could not refresh. Use Retry to reload it.`, true);
  }
}

function remove(path: string, name: string): void {
  openDialog("Delete record", [node("p", `Delete ${name}? Equipment and members with loan history can’t be deleted.`)],
    "Delete", () => change(path, "DELETE", "Record deleted."), true);
  cancel.focus();
}

function editAsset(item?: Equipment): void {
  const path = item ? `/api/equipment/${item.id}` : "/api/equipment";
  const content: HTMLElement[] = [
    input("Equipment name", "name", item?.name ?? "", 100),
    input("Category", "category", item?.category ?? "", 60),
    input("Asset tag", "tag", item?.tag ?? "", 32),
  ];
  if (item) content.push(button("Delete equipment", () => remove(path, item.name)));
  openDialog(item ? "Edit equipment" : "Add equipment", content, "Save equipment", data =>
    change(path, item ? "PUT" : "POST", "Equipment saved.", Object.fromEntries(data)));
}

function editMember(person?: Member): void {
  const path = person ? `/api/members/${person.id}` : "/api/members";
  const content: HTMLElement[] = [
    input("Full name", "name", person?.name ?? "", 100),
    input("Email address", "email", person?.email ?? "", 254, "email"),
  ];
  if (person) content.push(button("Delete member", () => remove(path, person.name)));
  openDialog(person ? "Edit member" : "Add member", content, "Save member", data =>
    change(path, person ? "PUT" : "POST", "Member saved.", Object.fromEntries(data)));
}

function checkout(asset?: number): void {
  if (!state) return;
  if (!state.members.length) {
    showNotice("Add a member before checking out equipment.", true);
    location.hash = "members";
    return;
  }
  const available = state.equipment.filter(item => item.status === "Available");
  const date = input("Due date", "dueOn", state.today, 10, "date");
  date.querySelector("input")!.min = state.today;
  openDialog("Check out equipment", [
    select("Equipment", "equipmentId", available, item => `${item.name} · ${item.tag}`, asset),
    select("Member", "memberId", state.members, person => `${person.name} · ${person.email}`),
    date,
  ], "Check out", data => change("/api/loans", "POST", "Equipment checked out.", {
    equipmentId: Number(data.get("equipmentId")),
    memberId: Number(data.get("memberId")),
    dueOn: data.get("dueOn"),
  }));
}

function returnLoan(loan: Loan): void {
  openDialog("Return equipment", [node("p", `Confirm that ${loan.member} returned ${loan.asset}.`)],
    "Confirm return", () => change(`/api/loans/${loan.id}/return`, "POST", "Equipment returned."));
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : "Something went wrong.";
}

form.addEventListener("submit", async event => {
  event.preventDefault();
  if (busy || !save) return;
  busy = true;
  const data = new FormData(form);
  const controls = Array.from(form.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLButtonElement>("input, select, button"));
  for (const control of controls) control.disabled = true;
  formError.hidden = true;
  try {
    await save(data);
    dialog.close();
    if (document.activeElement === document.body) primary.focus();
  } catch (error) {
    formError.textContent = errorMessage(error);
    formError.hidden = false;
  } finally {
    busy = false;
    for (const control of controls) control.disabled = false;
  }
});
close.addEventListener("click", () => dialog.close());
cancel.addEventListener("click", () => dialog.close());
dialog.addEventListener("cancel", event => { if (busy) event.preventDefault(); });
primary.addEventListener("click", () => {
  if (loadFailed) {
    void refresh().then(() => showNotice()).catch(() => {});
    return;
  }
  switch (view) {
    case "inventory": editAsset(); break;
    case "loans": checkout(); break;
    case "members": editMember(); break;
  }
});
search.addEventListener("input", render);
filter.addEventListener("change", render);
window.addEventListener("hashchange", () => {
  navigate();
  window.scrollTo(0, 0);
});
navigate();
void refresh().catch(() => {});

/** Reset filters and refresh the dashboard and registers after a retry or dataset change. */
async function reloadDataset(): Promise<void> {
  search.value = "";
  filter.value = "";
  showNotice();
  await refresh();
}

window.addEventListener("datasetloaded", () => void reloadDataset().catch(() => {}));
homeRetry.addEventListener("click", () => void reloadDataset().catch(() => {}));
