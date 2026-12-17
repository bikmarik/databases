const generate = document.querySelector<HTMLButtonElement>("#generate");
const status = document.querySelector<HTMLOutputElement>("#sample-status");

/** Ask PostgreSQL to load one preset, retrying only with explicit replacement consent. */
async function loadSample(replace = false): Promise<string | undefined> {
  const response = await fetch("/api/dataset", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ replace, previous: sessionStorage.getItem("desk-sample") ?? "" }),
  });
  if (response.status === 409 && !replace) {
    if (!window.confirm("Replace all equipment, members, and loan history with a different sample dataset? This cannot be undone.")) {
      return undefined;
    }
    return loadSample(true);
  }
  if (response.status === 503) throw new Error("Other changes are being saved. Try again in a moment.");
  if (!response.ok) throw new Error("Could not load a dataset. Try again.");
  const name: unknown = await response.json();
  if (typeof name !== "string" || !/^[a-z0-9-]+$/.test(name)) {
    throw new Error("Unexpected dataset response. Refresh to see the current records.");
  }
  return name;
}

/** Prevent duplicate clicks, report the selection, and refresh the visible register. */
async function generateDataset(): Promise<void> {
  if (!generate || !status || generate.disabled) return;
  generate.disabled = true;
  try {
    const name = await loadSample();
    if (!name) return;
    sessionStorage.setItem("desk-sample", name);
    const label = name.split("-").map(word => word.charAt(0).toUpperCase() + word.slice(1)).join(" ");
    status.textContent = label + " loaded";
    window.dispatchEvent(new Event("datasetloaded"));
  } catch (error) {
    status.textContent = error instanceof Error ? error.message : "Could not load a dataset.";
  } finally {
    generate.disabled = false;
  }
}

generate?.addEventListener("click", generateDataset);
