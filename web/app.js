function element(id) {
    const match = document.getElementById(id);
    if (!match)
        throw new Error(`Missing element: ${id}`);
    return match;
}
function node(tag, content = "", className = "") {
    const result = document.createElement(tag);
    result.textContent = content;
    result.className = className;
    return result;
}
const title = element("page-title");
const primary = element("primary");
const subtitle = element("subtitle");
const notice = element("notice");
const metrics = element("metrics");
const tableTitle = element("table-title");
const count = element("count");
const head = element("table-head");
const body = element("table-body");
const search = element("search");
const filter = element("filter");
const dialog = element("dialog");
const form = element("form");
const fields = element("fields");
const formError = element("form-error");
const submit = element("submit");
const cancel = element("cancel");
const close = element("close");
const views = {
    inventory: {
        title: "Inventory", table: "Equipment", search: "Search equipment",
        description: "Manage equipment and check assets out to members.",
        action: "Add equipment",
        columns: ["Equipment", "Asset tag", "Category", "Status", "Actions"],
        filters: ["Available", "On loan", "Overdue"],
    },
    loans: {
        title: "Loans", table: "Loan register", search: "Search loans",
        description: "Track checkouts, due dates, and returns.",
        action: "New checkout",
        columns: ["Equipment", "Member", "Checked out", "Due", "Returned", "Status", "Actions"],
        filters: ["On loan", "Overdue", "Returned"],
    },
    members: {
        title: "Members", table: "Member directory", search: "Search members",
        description: "Manage members and see who has equipment checked out.",
        action: "Add member",
        columns: ["Name", "Email", "Open loans", "Actions"],
        filters: [],
    },
};
let state;
let view = "inventory";
let loadFailed = false;
let busy = false;
let save;
async function request(path, method = "GET", data) {
    const response = await fetch(path, {
        method,
        headers: data ? { "Content-Type": "application/json" } : undefined,
        body: data ? JSON.stringify(data) : undefined,
    });
    const result = await response.json().catch(() => undefined);
    if (!response.ok) {
        throw new Error(result?.error ?? `Request failed (${response.status}).`);
    }
    return result;
}
function showNotice(message = "", error = false) {
    notice.textContent = message;
    notice.classList.toggle("error", error);
    notice.hidden = !message;
}
async function refresh() {
    try {
        state = await request("/api/desk");
        loadFailed = false;
    }
    catch (error) {
        state = undefined;
        loadFailed = true;
        showNotice(`Could not load the lending desk. ${errorMessage(error)}`, true);
        throw error;
    }
    finally {
        render();
    }
}
function button(label, action) {
    const result = node("button", label, "button");
    result.type = "button";
    result.addEventListener("click", action);
    return result;
}
function actions(...buttons) {
    const cell = node("td");
    const group = node("div", "", "actions");
    group.append(...buttons);
    cell.append(group);
    return cell;
}
function statusCell(status) {
    const cell = node("td");
    cell.append(node("span", status, `badge ${status.toLowerCase().replace(" ", "-")}`));
    return cell;
}
function row(...cells) {
    const result = node("tr");
    result.append(...cells);
    return result;
}
function displayDate(day) {
    if (!day)
        return "—";
    return new Intl.DateTimeFormat("en", {
        day: "numeric", month: "short", year: "numeric", timeZone: "UTC",
    }).format(new Date(`${day}T00:00:00Z`));
}
function matching(fields, status) {
    const query = search.value.trim().toLowerCase();
    return (!filter.value || filter.value === status) &&
        fields.some(field => String(field).toLowerCase().includes(query));
}
function inventoryRows(items) {
    return items.filter(item => matching([item.name, item.tag, item.category], item.status)).map(item => {
        const buttons = [button("Edit", () => editAsset(item))];
        if (item.status === "Available")
            buttons.unshift(button("Check out", () => checkout(item.id)));
        return row(node("td", item.name, "primary-cell"), node("td", item.tag, "mono"), node("td", item.category), statusCell(item.status), actions(...buttons));
    });
}
function loanRows(loans) {
    return loans.filter(loan => matching([loan.asset, loan.tag, loan.member], loan.status)).map(loan => {
        const returnButton = button("Return", () => returnLoan(loan));
        return row(node("td", loan.asset, "primary-cell"), node("td", loan.member), node("td", displayDate(loan.checkedOutOn), "mono"), node("td", displayDate(loan.dueOn), "mono"), node("td", displayDate(loan.returnedOn), "mono"), statusCell(loan.status), actions(...(loan.status === "Returned" ? [] : [returnButton])));
    });
}
function memberRows(members) {
    return members.filter(person => matching([person.name, person.email])).map(person => row(node("td", person.name, "primary-cell"), node("td", person.email), node("td", String(person.openLoans)), actions(button("Edit", () => editMember(person)))));
}
function render() {
    const config = views[view];
    title.textContent = config.title;
    subtitle.textContent = config.description;
    primary.textContent = loadFailed ? "Retry" : config.action;
    primary.disabled = !loadFailed && (!state ||
        (view === "loans" && (!state.members.length || !state.equipment.some(item => item.status === "Available"))));
    primary.title = state && primary.disabled ? "Add a member and make an asset available to start a checkout." : "";
    tableTitle.textContent = config.table;
    search.placeholder = config.search;
    metrics.hidden = !state || view !== "inventory";
    if (state && !metrics.hidden) {
        const totals = [
            ["Total equipment", state.equipment.length],
            ["Available", state.equipment.filter(item => item.status === "Available").length],
            ["On loan", state.loans.filter(loan => loan.status !== "Returned").length],
            ["Overdue", state.loans.filter(loan => loan.status === "Overdue").length],
        ];
        metrics.replaceChildren(...totals.map(([label, total]) => {
            const card = node("div", "", "metric");
            card.append(node("p", label), node("strong", String(total)));
            return card;
        }));
    }
    const header = node("tr");
    for (const column of config.columns) {
        const cell = node("th", column);
        cell.scope = "col";
        header.append(cell);
    }
    head.replaceChildren(header);
    const rows = state ? {
        inventory: () => inventoryRows(state.equipment),
        loans: () => loanRows(state.loans),
        members: () => memberRows(state.members),
    }[view]() : [];
    count.textContent = state ? `${rows.length} ${rows.length === 1 ? "record" : "records"}` : "";
    const empty = node("td", state
        ? (search.value || filter.value ? "No records match your filters." : "No records yet.")
        : (loadFailed ? "Data could not be loaded." : "Loading…"), "empty");
    empty.colSpan = config.columns.length;
    body.replaceChildren(...(rows.length ? rows : [row(empty)]));
}
function navigate() {
    const hash = location.hash.slice(1);
    view = hash === "loans" || hash === "members" ? hash : "inventory";
    for (const link of document.querySelectorAll("nav [data-view]")) {
        if (link.dataset.view === view)
            link.setAttribute("aria-current", "page");
        else
            link.removeAttribute("aria-current");
    }
    search.value = "";
    filter.replaceChildren(new Option("All statuses", ""), ...views[view].filters.map(value => new Option(value, value)));
    filter.hidden = !views[view].filters.length;
    render();
}
function input(label, name, value, maxLength, type = "text") {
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
function select(label, name, items, describe, selected) {
    const field = node("label", label);
    const control = node("select");
    control.name = name;
    control.required = true;
    control.append(new Option(`Select ${label.toLowerCase()}`, ""), ...items.map(item => new Option(describe(item), String(item.id))));
    control.value = selected === undefined ? "" : String(selected);
    field.append(control);
    return field;
}
function openDialog(heading, content, label, action, danger = false) {
    element("dialog-title").textContent = heading;
    fields.replaceChildren(...content);
    fields.querySelector("input, select, button")?.setAttribute("autofocus", "");
    submit.textContent = label;
    submit.classList.toggle("primary", !danger);
    submit.classList.toggle("danger", danger);
    formError.hidden = true;
    save = action;
    if (!dialog.open)
        dialog.showModal();
    else
        fields.querySelector("[autofocus]")?.focus();
}
async function change(path, method, message, data) {
    await request(path, method, data);
    showNotice(message);
    try {
        await refresh();
    }
    catch {
        showNotice(`${message} The view could not refresh. Use Retry to reload it.`, true);
    }
}
function remove(path, name) {
    openDialog("Delete record", [node("p", `Delete ${name}? Records with loan history are kept.`)], "Delete", () => change(path, "DELETE", "Record deleted."), true);
    cancel.focus();
}
function editAsset(item) {
    const path = item ? `/api/equipment/${item.id}` : "/api/equipment";
    const content = [
        input("Equipment name", "name", item?.name ?? "", 100),
        input("Category", "category", item?.category ?? "", 60),
        input("Asset tag", "tag", item?.tag ?? "", 32),
    ];
    if (item)
        content.push(button("Delete equipment", () => remove(path, item.name)));
    openDialog(item ? "Edit equipment" : "Add equipment", content, "Save equipment", data => change(path, item ? "PUT" : "POST", "Equipment saved.", Object.fromEntries(data)));
}
function editMember(person) {
    const path = person ? `/api/members/${person.id}` : "/api/members";
    const content = [
        input("Full name", "name", person?.name ?? "", 100),
        input("Email address", "email", person?.email ?? "", 254, "email"),
    ];
    if (person)
        content.push(button("Delete member", () => remove(path, person.name)));
    openDialog(person ? "Edit member" : "Add member", content, "Save member", data => change(path, person ? "PUT" : "POST", "Member saved.", Object.fromEntries(data)));
}
function checkout(asset) {
    if (!state)
        return;
    if (!state.members.length) {
        showNotice("Add a member before checking out equipment.", true);
        location.hash = "members";
        return;
    }
    const available = state.equipment.filter(item => item.status === "Available");
    const date = input("Due date", "dueOn", state.today, 10, "date");
    date.querySelector("input").min = state.today;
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
function returnLoan(loan) {
    openDialog("Return equipment", [node("p", `Confirm that ${loan.member} returned ${loan.asset}.`)], "Confirm return", () => change(`/api/loans/${loan.id}/return`, "POST", "Equipment returned."));
}
function errorMessage(error) {
    return error instanceof Error ? error.message : "Something went wrong.";
}
form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (busy || !save)
        return;
    busy = true;
    const data = new FormData(form);
    const controls = Array.from(form.querySelectorAll("input, select, button"));
    for (const control of controls)
        control.disabled = true;
    formError.hidden = true;
    try {
        await save(data);
        dialog.close();
        if (document.activeElement === document.body)
            primary.focus();
    }
    catch (error) {
        formError.textContent = errorMessage(error);
        formError.hidden = false;
    }
    finally {
        busy = false;
        for (const control of controls)
            control.disabled = false;
    }
});
close.addEventListener("click", () => dialog.close());
cancel.addEventListener("click", () => dialog.close());
dialog.addEventListener("cancel", event => { if (busy)
    event.preventDefault(); });
primary.addEventListener("click", () => {
    if (loadFailed) {
        void refresh().then(() => showNotice()).catch(() => { });
        return;
    }
    switch (view) {
        case "inventory":
            editAsset();
            break;
        case "loans":
            checkout();
            break;
        case "members":
            editMember();
            break;
    }
});
search.addEventListener("input", render);
filter.addEventListener("change", render);
window.addEventListener("hashchange", navigate);
navigate();
void refresh().catch(() => { });
export {};
