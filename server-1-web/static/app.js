"use strict";

const get = (id) => document.getElementById(id);
const state = { user: null, drives: [], owner: 0, parent: 0, view: "files", items: [], history: [], busy: false };
const statusByDrive = new Map();
const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const storageRoles = ["main", "standby", "archive"];
let submitEditor;
let queuedNoticeOwner;
let inventory;
let scanSequence = 0;
let serverPath = "";
let sortKey = "name";
let ascending = true;
const navigation = { files: { back: [], forward: [] }, servers: { back: [], forward: [] } };
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

function matchesSearch(name) {
  return name.toLowerCase().includes(get("search-items").value.trim().toLowerCase());
}

function fileGlyph(name) {
  const ext = name.split(".").pop().toLowerCase();
  if (["jpg", "png", "jpeg", "svg", "gif", "webp"].includes(ext)) return "file-earmark-image";
  if (["pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt"].includes(ext)) return "filetype-" + ext;
  if (["zip", "rar", "7z"].includes(ext)) return "file-earmark-zip";
  return "file-earmark-text";
}

function element(tag, className = "", text = "") {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function icon(name) {
  const node = element("i", "bi bi-" + name);
  node.setAttribute("aria-hidden", "true");
  return node;
}

function wirePasswordToggle(input, button, labelSuffix = "password") {
  function show(visible) {
    input.type = visible ? "text" : "password";
    const label = (visible ? "Hide " : "Show ") + labelSuffix;
    button.title = label;
    button.setAttribute("aria-label", label);
    button.replaceChildren(icon(visible ? "eye-slash" : "eye"));
  }
  button.addEventListener("click", () => show(input.type === "password"));
  return () => show(false);
}

const maskLoginPassword = wirePasswordToggle(get("login-password"), get("login-password-toggle"));

function action(label, glyph, callback, visibleLabel = label) {
  const button = element("button", "btn btn-sm btn-outline-secondary row-action");
  button.type = "button";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.append(icon(glyph), element("span", "", visibleLabel));
  button.addEventListener("click", callback);
  button.disabled = state.busy;
  return button;
}

async function api(path, options = {}) {
  const headers = { "X-FileSync": "1" };
  if (options.json) {
    headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(options.json);
    delete options.json;
  }
  const response = await fetch("/api" + path, { ...options, headers });
  const body = response.headers.get("Content-Type")?.includes("application/json") ? await response.json() : {};
  if (!response.ok) {
    if (response.status === 401 && state.user) showLogin("Your session expired. Sign in again.");
    throw new Error(body.error || "The request could not be completed.");
  }
  return body;
}

function notice(text = "", error = false) {
  queuedNoticeOwner = null;
  const node = get("message");
  node.textContent = text;
  node.className = "alert " + (error ? "alert-danger" : "alert-info");
  node.hidden = !text;
}

function showLogin(error = "") {
  scanSequence++;
  serverPath = "";
  navigation.servers = { back: [], forward: [] };
  navigation.files = { back: [], forward: [] };
  get("search-items").value = "";
  inventory = null;
  get("server-list").replaceChildren();
  get("server-owner").replaceChildren();
  state.user = null;
  statusByDrive.clear();
  get("workspace").hidden = true;
  if (get("editor").open) get("editor").close();
  get("login").hidden = false;
  maskLoginPassword();
  get("login-error").textContent = error;
  get("login-error").hidden = !error;
}

function ownDrive() {
  return state.user?.id === state.owner;
}

function driveURL(suffix) {
  return "/drives/" + state.owner + suffix;
}

async function openWorkspace(user) {
  state.user = user;
  state.owner = user.id;
  state.parent = 0;
  state.view = "files";
  state.items = [];
  state.history = [];
  get("username").textContent = user.username;
  get("username").title = user.username;
  get("role").textContent = user.admin ? "Administrator" : "Member";
  get("nav-users").hidden = !user.admin;
  get("nav-servers").hidden = !user.admin;
  get("login").hidden = true;
  get("workspace").hidden = false;
  notice();
  await perform(async () => {
    await loadDrives();
    await loadView();
  });
}

async function loadDrives() {
  state.drives = await api("/drives");
}

async function loadView() {
  if (state.view === "archive") {
    state.history = await api(driveURL("/history"));
  } else {
    state.items = await api(driveURL("/entries"));
  }
  render();
}

function countLabel(value, role) {
  if (value === undefined) return "—";
  const noun = role === "archive" ? "version" : "file";
  return value.toLocaleString() + " " + noun + (value === 1 ? "" : "s");
}

function displayStatus() {
  const statuses = statusByDrive.get(state.owner);
  const drive = state.drives.find((item) => item.id === state.owner);
  get("storage-scope").textContent = state.view === "users" ? "All user drives"
    : ownDrive() ? "My drive" : (drive?.username ?? "") + "’s drive";
  for (const role of storageRoles) {
    let label = statuses?.[role] || drive?.replicas?.[role] || (drive?.pending ? "Pending" : "Awaiting sync");
    let count = drive?.counts?.[role];
    if (state.view === "users") {
      const observed = state.drives.filter((item) => item.counts?.[role] !== undefined);
      const total = observed.reduce((sum, item) => sum + item.counts[role], 0);
      count = observed.length === state.drives.length && observed.length > 0 ? total : undefined;
      label = observed.length < state.drives.length ? "Awaiting counts"
        : state.drives.some((item) => item.pending || item.replicas?.[role] !== "Up to date")
          ? "Last count" : "Up to date";
    }
    const node = get("status-" + role);
    node.textContent = label;
    node.dataset.state = label;
    get("count-" + role).textContent = countLabel(count, role);
  }
}

function updateReplication(result, successMessage, owner = state.owner) {
  statusByDrive.set(owner, result.replicas);
  const drive = state.drives.find((item) => item.id === owner);
  if (drive) {
    drive.counts = { ...drive.counts, ...result.counts };
    drive.replicas = result.replicas;
    drive.pending = storageRoles.some((role) => result.replicas[role] !== "Up to date");
  }
  displayStatus();
  const complete = storageRoles.every((role) => result.replicas[role] === "Up to date");
  if (complete) notice(successMessage);
  else if (result.replicas.main === "Up to date" && result.replicas.archive === "Queued") {
    notice(successMessage + " Replication is queued for the next 3-minute sync.");
  } else {
    notice("Some copies are pending. File Sync will retry at the next 3-minute sync.");
  }
  if (!complete) queuedNoticeOwner = owner;
}

function bytes(size) {
  if (size < 1024) return size + " B";
  if (size < 1024 * 1024) return (size / 1024).toFixed(1) + " KB";
  return (size / (1024 * 1024)).toFixed(1) + " MB";
}

function renderPath(ownerName) {
  const nav = get("breadcrumbs");
  const chain = [];
  const travel = navigation[state.view];
  if (state.view === "servers") {
    chain.push({ id: "", name: "All drives" });
    const parts = serverPath ? serverPath.split("/") : [];
    parts.forEach((part, index) => {
      const owner = index === 0 && state.drives.find((drive) => String(drive.id) === part);
      chain.push({ id: parts.slice(0, index + 1).join("/"), name: owner ? owner.username : part });
    });
  } else if (state.view === "archive") {
    chain.push({ name: "Archive" });
  } else {
    let folder = state.items.find((item) => item.id === state.parent && item.folder);
    while (folder) {
      chain.unshift(folder);
      folder = state.items.find((item) => item.id === folder.parent);
    }
    chain.unshift({ id: 0, name: ownDrive() ? "My drive" : ownerName });
  }
  get("travel").hidden = !travel;
  if (travel) {
    get("previous-location").disabled = state.busy || !travel.back.length;
    get("next-location").disabled = state.busy || !travel.forward.length;
    get("parent-location").disabled = state.busy || chain.length < 2;
    get("parent-location").onclick = () => gotoFolder(chain.at(-2).id);
  }
  nav.replaceChildren(icon(state.view === "servers" ? "hdd-stack" : travel ? "folder2-open" : "archive"));
  for (const [index, item] of chain.entries()) {
    nav.append(icon("chevron-right"));
    if (index === chain.length - 1) {
      const current = element("span", "", item.name);
      current.setAttribute("aria-current", "location");
      nav.append(current);
    } else {
      const link = element("button", "crumb", item.name);
      link.type = "button";
      link.disabled = state.busy;
      link.addEventListener("click", () => gotoFolder(item.id));
      nav.append(link);
    }
  }
  nav.scrollLeft = nav.scrollWidth;
}

function downloadLink(url) {
  const link = element("a", "btn btn-sm btn-outline-secondary row-action");
  link.href = "/api" + url;
  link.title = "Download";
  link.setAttribute("aria-label", "Download");
  link.append(icon("download"), element("span", "", "Download"));
  return link;
}

function row(item, archived) {
  const tr = element("tr");
  const name = element("div", "file-name");
  const glyph = element("span", item.folder ? "file-icon folder" : "file-icon");
  glyph.append(icon(item.folder ? "folder-fill" : fileGlyph(item.name)));
  name.append(glyph);
  if (item.folder) {
    const open = element("button", "open-folder", item.name);
    open.type = "button";
    open.disabled = state.busy;
    open.addEventListener("click", () => gotoFolder(item.id));
    glyph.addEventListener("click", () => gotoFolder(item.id));
    name.append(open);
  } else {
    const label = element("span", "", item.name);
    if (archived) {
      label.append(element("small", "", [item.folder_path, "Version " + item.number, item.deleted ? "Deleted" : item.current ? "Current" : ""].filter(Boolean).join(" · ")));
    }
    name.append(label);
  }
  const cell = element("td");
  cell.append(name);
  tr.append(cell, element("td", "file-date", dateFormat.format(new Date(archived ? item.created : item.updated))));
  tr.append(element("td", "file-size", item.folder ? "—" : bytes(item.size)));
  const actions = element("td", "text-end");
  if (!item.folder) {
    const url = driveURL("/files/" + (archived ? item.entry : item.id));
    actions.append(downloadLink(url + (archived ? "?version=" + item.number : "")));
    if (ownDrive() && !item.current) {
      const button = archived
        ? action("Restore version", "arrow-counterclockwise", () => restoreDialog(item), "Restore")
        : action("Delete file", "trash", () => deleteDialog(item), "Delete");
      button.classList.add("ms-1", archived ? "restore-action" : "danger-action");
      actions.append(button);
    }
  }
  tr.append(actions);
  return tr;
}

async function openDrive(id) {
  navigation.files = { back: [], forward: [] };
  get("search-items").value = "";
  state.owner = id;
  state.parent = 0;
  state.items = [];
  state.history = [];
  state.view = "files";
  notice();
  await loadView();
}

function renderUsers() {
  const rows = state.drives.map((drive) => {
    const tr = element("tr");
    const role = drive.admin ? "Administrator" : "Member";
    tr.append(element("td", "fw-semibold", drive.username), element("td", "", role));
    const cell = element("td", "text-end");
    const open = action("Open drive for " + drive.username, "folder2-open", () => perform(() => openDrive(drive.id)), "Open drive");
    open.classList.add("open-drive-action");
    cell.append(open);
    tr.append(cell);
    return tr;
  });
  get("users").replaceChildren(...rows);
}

function serverDrives() {
  const select = get("server-owner");
  const selected = select.value;
  select.replaceChildren(new Option("All drives", ""));
  for (const drive of state.drives) {
    select.add(new Option(drive.username, String(drive.id)));
  }
  select.value = selected;
  if (select.selectedIndex < 0) select.value = "";
}

function folderContents(server, role, owners) {
  const prefix = serverPath ? serverPath + "/" : "";
  const entries = new Map();
  const search = get("search-items").value.trim();
  let files = 0;
  let folders = 0;
  for (const item of server.items) {
    if (!item.path.startsWith(prefix)) continue;
    let logical = item.path;
    let version = 0;
    let entry;
    if (role === "archive" && item.path.split("/").includes(".versions")) {
      const match = item.path.match(/^(.+)\/\.versions\/(\d+)\/(\d+)\/([^/]+)$/);
      if (!match || item.folder) continue;
      logical = match[1] + "/" + match[4];
      entry = Number(match[2]);
      version = Number(match[3]);
    }
    const relative = logical.slice(prefix.length);
    const name = relative.split("/").at(-1);
    const label = owners.get(logical)?.username || name;
    if (item.folder) folders++;
    else files++;
    if (search ? !matchesSearch(label) : relative.includes("/")) continue;
    if (!entries.has(logical)) {
      entries.set(logical, { path: logical, label, folder: item.folder, copies: [] });
    }
    entries.get(logical).copies.push({ ...item, entry, version });
  }
  const items = [...entries.values()].sort((a, b) =>
    Number(b.folder) - Number(a.folder) || collator.compare(a.label, b.label));
  return { items, files, folders };
}

function restoreServerFile(item, owner) {
  const destination = owner.username + "/" + item.path.slice(item.path.indexOf("/") + 1);
  const fields = [
    element("p", "text-break mb-2", "Restore “" + destination + "” to Main and Standby?"),
    element("p", "text-secondary small", "The selected version will replace any current copy in this folder."),
  ];
  const versions = element("select", "form-select");
  versions.id = "restore-version";
  const label = element("label", "form-label", "Archive version");
  label.htmlFor = versions.id;
  for (const [index, copy] of item.copies.entries()) {
    const info = [dateFormat.format(new Date(copy.modified)), bytes(copy.size)];
    versions.add(new Option("Version " + copy.version + " · " + info.join(" · "), String(index)));
  }
  fields.push(label, versions);
  dialog("Restore file", "Restore", fields, async () => {
    const copy = item.copies[versions.selectedIndex];
    const endpoint = "/drives/" + owner.id + "/files/" + copy.entry + "/restore/" + copy.version;
    const result = await api(endpoint, { method: "POST" });
    const complete = ["main", "standby"].every((role) => result.replicas[role] === "Up to date");
    notice(complete ? "Restored “" + item.label + "” to Main and Standby."
      : "Restore requested. Pending copies will retry at the next sync.");
    statusByDrive.delete(owner.id);
    await scanServers();
  });
}

function serverEntry(item, root, expanded, owner) {
  const fullPath = root + "/" + item.path;
  if (item.folder) {
    const button = element("button", "server-folder");
    button.type = "button";
    button.title = fullPath;
    button.disabled = state.busy;
    button.append(icon("folder-fill"), element("span", "", item.label));
    button.addEventListener("click", () => gotoFolder(item.path));
    return button;
  }
  const file = element("details", "server-file");
  file.dataset.key = root + "/" + item.copies[0].path;
  file.open = expanded.has(file.dataset.key);
  const summary = element("summary");
  const caption = element("span", "", item.label);
  const count = item.copies.length;
  const description = count > 1 ? count + " versions" : bytes(item.copies[0].size);
  caption.append(element("small", "", description));
  summary.append(icon(fileGlyph(item.label)), caption);
  if (owner && item.copies[0].entry) {
    const restore = action("Restore " + item.label, "arrow-counterclockwise", (event) => {
      event.preventDefault();
      restoreServerFile(item, owner);
    }, "Restore");
    restore.className = "btn btn-sm btn-outline-primary server-action";
    summary.append(restore);
  }
  if (owner && item.copies[0].entryId) {
    const remove = action("Delete " + item.label, "trash", (event) => {
      event.preventDefault();
      const name = owner.username + "/" + item.path.slice(item.path.indexOf("/") + 1);
      deleteDialog({ id: item.copies[0].entryId, name }, owner.id);
    }, "Delete");
    remove.className = "btn btn-sm btn-outline-danger server-action";
    summary.append(remove);
  }
  summary.append(icon("chevron-down"));
  file.append(summary);
  item.copies.sort((a, b) => b.version - a.version);
  for (const copy of item.copies) {
    const detail = element("div", "copy-info");
    const date = new Date(copy.modified).toLocaleString();
    const label = copy.version ? "Version " + copy.version + " · " + bytes(copy.size) + " · " : "";
    detail.append(element("small", "", label + date), element("code", "", root + "/" + copy.path));
    file.append(detail);
  }
  return file;
}

function renderServers() {
  const selected = get("server-owner").value;
  get("sync").hidden = !selected;
  if (!inventory) return;
  const owners = new Map(state.drives.map((drive) => [String(drive.id), drive]));
  const titles = { main: "Main #2", standby: "Standby #3", archive: "Archive #4" };
  const list = get("server-list");

  const cards = storageRoles.map((role) => {
    const server = inventory.servers[role];
    const card = element("article", "server-card");
    card.dataset.role = role;
    const header = element("header");
    const title = element("h2", "", titles[role]);
    const online = server.status === "Online";
    title.append(element("small", online ? "" : "unavailable", server.status));
    const prefix = serverPath ? serverPath + "/" : "";
    header.append(title, element("code", "", server.root + "/" + prefix));
    const tree = element("div", "server-tree");
    card.append(header, tree);
    if (!online) {
      tree.append(element("p", "", "Contents unavailable. Refresh to retry."));
      return card;
    }
    const { items, files, folders } = folderContents(server, role, owners);
    header.append(element("p", "", countLabel(files, role) + " · " + folders + (folders === 1 ? " folder" : " folders")));
    const previous = list.dataset.path === serverPath ? list.querySelector('[data-role="' + role + '"] .server-tree') : null;
    const expanded = new Set([...(previous?.querySelectorAll("details[open]") || [])].map((node) => node.dataset.key));
    for (const item of items) {
      const owner = owners.get(item.path.split("/")[0]);
      tree.append(serverEntry(item, server.root, expanded, owner));
    }
    if (previous) tree.dataset.scroll = previous.scrollTop;
    if (!items.length) {
      const exists = !serverPath || server.items.some((item) => item.path === serverPath && item.folder);
      const empty = get("search-items").value.trim() ? "No matches" : "Empty folder";
      tree.append(element("p", "tree-empty", exists ? empty : "Folder missing on this server"));
    }
    return card;
  });
  list.dataset.path = serverPath;
  list.replaceChildren(...cards);
  for (const tree of list.querySelectorAll(".server-tree")) tree.scrollTop = Number(tree.dataset.scroll || 0);
  const time = (date) => new Date(date).toLocaleTimeString();
  get("scan-time").textContent = "Checked " + time(inventory.checked) + " · Next sync " + time(inventory.nextSync);
}

let scanning = false;
async function scanServers() {
  const sequence = ++scanSequence;
  scanning = true;
  if (!inventory) get("scan-time").textContent = "Reading storage servers…";
  try {
    const result = await api("/servers");
    if (sequence !== scanSequence || state.view !== "servers" || !state.user?.admin) return;
    inventory = result;
    renderServers();
  } catch (error) {
    if (sequence === scanSequence) get("scan-time").textContent = "Refresh failed. " + error.message;
  } finally {
    if (sequence === scanSequence) scanning = false;
  }
}

function render() {
  if (!state.user) return;
  const owner = state.drives.find((drive) => drive.id === state.owner);
  const ownerName = owner?.username || state.user.username;
  const archived = state.view === "archive";
  const users = state.view === "users";
  const servers = state.view === "servers" && state.user.admin;
  for (const view of ["files", "archive", "users", "servers"]) {
    get("nav-" + view).setAttribute("aria-current", state.view === view ? "page" : "false");
  }
  get("explorer-bar").hidden = users;
  if (!users) renderPath(ownerName);
  get("search-items").placeholder = servers ? "Search server folders" : archived ? "Search archive" : "Search this folder";
  get("servers-panel").hidden = !servers;
  get("file-panel").hidden = users || servers;
  get("users-panel").hidden = !users;
  get("storage-panel").hidden = archived || servers;
  get("back-to-drive").hidden = users || servers || ownDrive();
  get("create-from-users").hidden = !users || !state.user.admin;
  get("sync").hidden = state.view !== "files";
  if (servers) {
    get("view-title").textContent = "Storage servers";
    get("view-description").textContent = "Open a folder to compare its contents on all three servers. Select a file to see its storage path.";
    renderServers();
    return;
  }
  if (users) {
    get("view-title").textContent = "Users";
    get("view-description").textContent = "Manage accounts and open their drives.";
    renderUsers();
    displayStatus();
    return;
  }
  get("view-title").textContent = archived ? (ownDrive() ? "Archive" : ownerName + "’s archive")
    : (ownDrive() ? "My drive" : ownerName + "’s drive");
  get("view-description").textContent = archived
    ? (ownDrive() ? "Restore an individual file or an earlier version." : "Browse saved versions for this drive.")
    : "Uploads go to Main first. Standby and Archive sync every 3 minutes.";
  get("panel-title").textContent = archived ? "Version history" : "Files and folders";
  get("date-column").textContent = archived ? "Version saved" : "Modified";
  get("file-actions").hidden = archived || !ownDrive();
  const source = archived ? state.history : state.items.filter((item) => item.parent === state.parent);
  const visible = source.filter((item) => matchesSearch(item.name) || (archived && matchesSearch(item.folder_path)));
  visible.sort((a, b) => {
    if (a.folder !== b.folder) return Number(b.folder) - Number(a.folder);
    let difference = collator.compare(a.name, b.name);
    if (sortKey === "size") difference = a.size - b.size;
    if (sortKey === "date") difference = Date.parse(a.created || a.updated) - Date.parse(b.created || b.updated);
    return ascending ? difference : -difference;
  });
  for (const button of document.querySelectorAll("[data-sort]")) {
    button.parentElement.setAttribute("aria-sort", button.dataset.sort === sortKey ? (ascending ? "ascending" : "descending") : "none");
  }
  get("item-count").textContent = visible.length + (visible.length === 1 ? " item" : " items");
  get("files").replaceChildren(...visible.map((item) => row(item, archived)));
  get("listing").hidden = visible.length === 0;
  get("empty").hidden = visible.length !== 0;
  get("empty-icon").className = "bi bi-" + (archived ? "archive" : "folder2-open");
  get("empty-title").textContent = archived ? "No archived versions" : "This folder is empty";
  get("empty-description").textContent = archived ? "Saved versions appear here after sync." : ownDrive() ? "Upload a file or create a folder to get started." : "This drive has no files in the selected folder.";
  if (!visible.length && get("search-items").value.trim()) {
    get("empty-title").textContent = "No matches";
    get("empty-description").textContent = "Try another name or clear your search.";
  }
  displayStatus();
}

function setBusy(busy) {
  state.busy = busy;
  for (const id of ["nav-servers", "refresh-servers", "server-owner"]) get(id).disabled = busy;
  for (const id of ["nav-files", "nav-archive", "nav-users", "new-folder", "new-file", "choose-files", "back-to-drive", "sync", "create-from-users", "logout"]) get(id).disabled = busy;
  if (busy) get("creation-menu").open = false;
  render();
}

async function perform(task) {
  if (state.busy) return;
  setBusy(true);
  try {
    await task();
  } catch (error) {
    notice(error.message, true);
  } finally {
    setBusy(false);
  }
}

function gotoFolder(id, direction) {
  const travel = navigation[state.view];
  if (state.busy || !travel) return;
  const current = state.view === "servers" ? serverPath : state.parent;
  if (direction) {
    if (!travel[direction].length) return;
    travel[direction === "back" ? "forward" : "back"].push(current);
    id = travel[direction].pop();
  } else {
    if (id === current) return;
    travel.back.push(current);
    travel.forward = [];
  }
  get("search-items").value = "";
  if (state.view === "servers") {
    serverPath = id;
    get("server-owner").value = id.split("/")[0];
  } else {
    state.parent = id;
  }
  render();
}

get("previous-location").onclick = () => gotoFolder(null, "back");
get("next-location").onclick = () => gotoFolder(null, "forward");
get("search-items").addEventListener("input", render);
for (const button of document.querySelectorAll("[data-sort]")) {
  button.onclick = () => {
    ascending = sortKey === button.dataset.sort ? !ascending : button.dataset.sort !== "date";
    sortKey = button.dataset.sort;
    render();
  };
}
for (const layout of ["details", "icons"]) {
  get(layout + "-layout").onclick = () => {
    get("listing").classList.toggle("icons-layout", layout === "icons");
    for (const option of ["details", "icons"]) {
      get(option + "-layout").setAttribute("aria-pressed", String(layout === option));
    }
  };
}

function field(label, name, kind = "text", hintText = "") {
  const wrapper = element("div", "mb-3");
  const title = element("label", "form-label", label);
  const input = element(kind === "textarea" ? "textarea" : "input", "form-control");
  title.htmlFor = input.id = "field-" + name;
  input.name = name;
  if (kind === "textarea") input.rows = 5;
  else {
    input.type = kind;
    input.required = true;
  }
  wrapper.append(title);
  const hint = hintText ? element("div", "form-text", hintText) : null;
  if (hint) {
    hint.id = input.id + "-hint";
    input.setAttribute("aria-describedby", hint.id);
  }
  if (name === "name") input.maxLength = 180;
  if (kind === "password") {
    input.pattern = ".{8}";
    input.title = "Exactly 8 characters";
    input.autocomplete = "new-password";
    input.addEventListener("input", () => {
      const characters = [...input.value];
      if (characters.length > 8) input.value = characters.slice(0, 8).join("");
    });
    const group = element("div", "input-group");
    const toggle = element("button", "btn btn-outline-secondary icon-btn");
    toggle.type = "button";
    toggle.setAttribute("aria-controls", input.id);
    wirePasswordToggle(input, toggle, name === "confirmation" ? "password confirmation" : "password")();
    group.append(input, toggle);
    wrapper.append(group);
  } else {
    wrapper.append(input);
  }
  if (hint) wrapper.append(hint);
  return wrapper;
}

function dialog(title, button, fields, callback) {
  get("editor-title").textContent = title;
  get("editor-fields").replaceChildren(...fields);
  get("editor-error").hidden = true;
  get("confirm-dialog").textContent = button;
  get("confirm-dialog").className = "btn " + (button === "Delete" ? "btn-danger" : "btn-primary");
  submitEditor = callback;
  get("editor").showModal();
}

async function saveFile(name, data) {
  const query = new URLSearchParams({ name, parent: state.parent });
  return api(driveURL("/files?") + query, { method: "PUT", body: data });
}

function deleteDialog(item, owner = state.owner) {
  dialog("Delete file", "Delete", [element("p", "mb-0", "Remove “" + item.name + "” from Main and Standby? Saved versions remain available in Archive after sync.")], async () => {
    const result = await api("/drives/" + owner + "/files/" + item.id, { method: "DELETE" });
    updateReplication(result, "Removed from Main and Standby.", owner);
    if (state.view === "servers") await scanServers();
    else await loadView();
  });
}

function restoreDialog(item) {
  dialog("Restore version", "Restore", [element("p", "mb-0", "Make version " + item.number + " of “" + item.name + "” the current file?")], async () => {
    const result = await api(driveURL("/files/" + item.entry + "/restore/" + item.number), { method: "POST" });
    updateReplication(result, "Version restored to your drive.");
    await loadView();
  });
}

get("login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = event.currentTarget;
  const submit = form.querySelector('button[type="submit"]');
  submit.disabled = true;
  try {
    const user = await api("/login", { method: "POST", json: Object.fromEntries(new FormData(form)) });
    form.reset();
    maskLoginPassword();
    await openWorkspace(user);
  } catch (error) {
    showLogin(error.message);
  } finally {
    submit.disabled = false;
  }
});

get("logout").addEventListener("click", () => perform(async () => {
  await api("/logout", { method: "POST" });
  showLogin();
}));

for (const view of ["files", "archive"]) {
  get("nav-" + view).addEventListener("click", () => perform(async () => {
    state.view = view;
    get("search-items").value = "";
    sortKey = view === "archive" ? "date" : "name";
    ascending = view === "files";
    notice();
    await loadView();
  }));
}

get("nav-users").addEventListener("click", () => perform(async () => {
  notice();
  await loadDrives();
  state.view = "users";
}));

get("back-to-drive").addEventListener("click", () => perform(() => openDrive(state.user.id)));

get("nav-servers").addEventListener("click", () => perform(async () => {
  notice();
  await loadDrives();
  state.view = "servers";
  get("search-items").value = "";
  serverDrives();
  render();
  await scanServers();
}));
get("server-owner").addEventListener("change", () => {
  notice();
  gotoFolder(get("server-owner").value);
});
get("refresh-servers").addEventListener("click", () => perform(async () => {
  await loadDrives();
  serverDrives();
  await scanServers();
}));

get("sync").addEventListener("click", () => perform(async () => {
  notice("Syncing this drive…");
  if (state.view === "servers") {
    const owner = get("server-owner").value;
    if (!owner) return;
    const result = await api("/drives/" + owner + "/sync", { method: "POST" });
    const complete = storageRoles.every((role) => result.replicas[role] === "Up to date");
    notice(complete ? "Drive synced. Storage copies are up to date." : "Some copies are pending. The next scheduled sync will retry.");
    await scanServers();
    return;
  }
  const result = await api(driveURL("/sync"), { method: "POST" });
  updateReplication(result, "Drive synced. Storage copies are up to date.");
  await loadView();
}));

get("new-folder").addEventListener("click", () => {
  dialog("New folder", "Create folder", [field("Folder name", "name")], async (form) => {
    const result = await api(driveURL("/folders"), { method: "POST", json: { name: form.get("name"), parent: state.parent } });
    updateReplication(result, "Folder created.");
    await loadView();
  });
});

get("new-file").addEventListener("click", () => {
  get("creation-menu").open = false;
  dialog("New text file", "Create file", [field("File name", "name"), field("Contents", "content", "textarea")], async (form) => {
    const result = await saveFile(form.get("name"), form.get("content"));
    updateReplication(result, "File saved.");
    await loadView();
  });
});

get("choose-files").addEventListener("click", () => get("file-input").click());
get("file-input").addEventListener("change", () => perform(async () => {
  const input = get("file-input");
  const selected = [...input.files];
  input.value = "";
  const errors = [];
  for (const file of selected) {
    if (!state.user) return;
    notice("Uploading " + file.name + "…");
    try {
      updateReplication(await saveFile(file.name, file), selected.length === 1 ? "Uploaded to Main." : "Files uploaded to Main.");
    } catch (error) {
      errors.push(file.name + " — " + error.message);
    }
  }
  if (errors.length) notice(errors.join(" "), true);
  if (state.user) await loadView();
}));

function createAccountDialog() {
  const usernameField = field("Username", "username", "text", "Use 3–32 characters. Spaces are allowed. This is the name used to sign in.");
  const passwordField = field("Password", "password", "password", "Exactly 8 characters.");
  const confirmationField = field("Confirm password", "confirmation", "password");
  const username = usernameField.querySelector("input");
  username.placeholder = "User 1";
  username.autocomplete = "username";
  username.spellcheck = false;
  username.setAttribute("autocapitalize", "none");
  username.autofocus = true;
  username.addEventListener("input", () => {
    const valid = /^[\p{L}\p{Nd}][\p{L}\p{Nd}\p{M} ._-]{2,31}$/u.test(username.value.trim());
    username.setCustomValidity(valid ? "" : "Use 3–32 characters starting with a letter or number. Spaces, dots, underscores, and hyphens are allowed.");
  });
  const password = passwordField.querySelector("input");
  const confirmation = confirmationField.querySelector("input");
  function validateConfirmation() {
    confirmation.setCustomValidity(confirmation.value && confirmation.value !== password.value ? "Passwords do not match." : "");
  }
  password.addEventListener("input", validateConfirmation);
  confirmation.addEventListener("input", validateConfirmation);
  dialog("Create account", "Create account", [usernameField, passwordField, confirmationField], async (form) => {
    await api("/accounts", { method: "POST", json: {
      username: form.get("username").trim(), password: form.get("password"),
    } });
    await loadDrives();
    notice("Account created.");
  });
}

get("create-from-users").addEventListener("click", createAccountDialog);

for (const id of ["close-dialog", "cancel-dialog"]) {
  get(id).addEventListener("click", () => get("editor").close());
}
get("editor").addEventListener("cancel", (event) => {
  if (state.busy) event.preventDefault();
});
get("editor-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  if (state.busy) return;
  const data = new FormData(event.currentTarget);
  const controls = ["confirm-dialog", "cancel-dialog", "close-dialog"];
  for (const id of controls) get(id).disabled = true;
  get("editor-error").hidden = true;
  setBusy(true);
  try {
    await submitEditor(data);
    get("editor").close();
  } catch (error) {
    get("editor-error").textContent = error.message;
    get("editor-error").hidden = false;
  } finally {
    for (const id of controls) get(id).disabled = false;
    setBusy(false);
  }
});

api("/me").then(openWorkspace).catch((error) => {
  showLogin(error.message === "Sign in to continue." ? "" : error.message);
});

setInterval(() => {
  if (!state.user || state.busy || get("editor").open) return;
  const current = state.user;
  api("/drives").then(async (drives) => {
    if (state.user !== current || state.busy) return;
    const changed = JSON.stringify(drives) !== JSON.stringify(state.drives);
    const drive = drives.find((item) => item.id === state.owner);
    const previous = state.drives.find((item) => item.id === state.owner);
    state.drives = drives;
    statusByDrive.clear();
    if (state.view === "users" && changed) renderUsers();
    if (state.view === "servers") {
      if (changed) serverDrives();
      if (!scanning && !document.hidden) await scanServers();
      return;
    }
    displayStatus();
    if (drive && !drive.pending && queuedNoticeOwner === state.owner) {
      notice("Sync complete. Storage copies are up to date.");
    }
    if (state.view === "archive" && drive && previous &&
        (previous.pending !== drive.pending || previous.counts?.archive !== drive.counts?.archive)) {
      const history = await api(driveURL("/history"));
      if (state.user === current && !state.busy && state.owner === drive.id && state.view === "archive") {
        state.history = history;
        render();
      }
    }
  }).catch(() => {});
}, 10000);
