"use strict";

// Configuration for the three API endpoints exposed by the server.
const ENDPOINTS = {
  "/articles": {
    search: false,
    limitParam: "count",
    limitLabel: "Count",
    limitHint: "Number of articles to return (default 10).",
  },
  "/articles/recent": {
    search: false,
    limitParam: "limit",
    limitLabel: "Limit",
    limitHint: "Number of recent articles to return (default 10).",
  },
  "/search": {
    search: true,
    limitParam: "limit",
    limitLabel: "Limit",
    limitHint: "Maximum number of matches to return (default 10).",
  },
};

const STORAGE_KEY = "go-news-explorer";
const REQUEST_TIMEOUT_MS = 35000;

const form = document.getElementById("request-form");
const endpointSelect = document.getElementById("endpoint");
const queryField = document.getElementById("query-field");
const queryInput = document.getElementById("query");
const limitInput = document.getElementById("limit");
const limitLabel = document.getElementById("limit-label");
const limitHint = document.getElementById("limit-hint");
const requestUrl = document.getElementById("request-url");
const submitButton = document.getElementById("submit");
const statusEl = document.getElementById("status");
const resultsEl = document.getElementById("results");
const rawContainer = document.getElementById("raw-container");
const rawJson = document.getElementById("raw-json");

let pendingController = null;

// el creates an element with an optional class and text content. Feed-provided
// strings always go through textContent to avoid injecting HTML.
function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined && text !== null) node.textContent = text;
  return node;
}

function currentEndpoint() {
  return ENDPOINTS[endpointSelect.value] ? endpointSelect.value : "/articles";
}

// sanitizeLimit returns a positive integer or null for invalid input. Invalid
// values are omitted from the request so the server default applies.
function sanitizeLimit(raw) {
  const value = Number(raw);
  return Number.isInteger(value) && value > 0 ? value : null;
}

function buildRequest() {
  const endpoint = currentEndpoint();
  const config = ENDPOINTS[endpoint];
  const path = new URL(endpoint.slice(1), document.baseURI).pathname;
  const params = new URLSearchParams();

  if (config.search) {
    const query = queryInput.value.trim();
    if (query !== "") params.set("q", query);
  }

  const limit = sanitizeLimit(limitInput.value);
  if (limit !== null) params.set(config.limitParam, String(limit));

  const queryString = params.toString();
  return queryString === "" ? path : `${path}?${queryString}`;
}

function updatePreview() {
  requestUrl.textContent = buildRequest();
}

function syncEndpointFields() {
  const config = ENDPOINTS[currentEndpoint()];

  queryField.hidden = !config.search;
  queryInput.required = config.search;
  limitLabel.textContent = config.limitLabel;
  limitHint.textContent = config.limitHint;

  updatePreview();
}

function savePrefs() {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({
      endpoint: endpointSelect.value,
      limit: limitInput.value,
    }));
  } catch (_) {
    // localStorage can be unavailable (e.g. private mode); preferences are optional.
  }
}

function restorePrefs() {
  try {
    const prefs = JSON.parse(localStorage.getItem(STORAGE_KEY) || "{}");

    if (typeof prefs.endpoint === "string" && ENDPOINTS[prefs.endpoint]) {
      endpointSelect.value = prefs.endpoint;
    }
    if (typeof prefs.limit === "string" && sanitizeLimit(prefs.limit) !== null) {
      limitInput.value = prefs.limit;
    }
  } catch (_) {
    // Ignore unavailable or malformed preferences.
  }
}

function setStatus(text, kind) {
  statusEl.textContent = text;
  statusEl.className = "status" + (kind ? ` ${kind}` : "");
}

function setLoading(loading) {
  submitButton.disabled = loading;
  submitButton.textContent = loading ? "Loading…" : "Run request";
}

function formatDate(value) {
  if (!value) return "unknown date";

  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return String(value);

  return date.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

function articleCard(article, score) {
  const card = el("article", "card");

  const header = el("div", "card-header");
  const title = el("h3", "card-title");
  const titleText = article && article.Title ? article.Title : "(untitled)";

  if (article && article.Link) {
    const link = el("a", "", titleText);
    link.href = article.Link;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    title.append(link);
  } else {
    title.textContent = titleText;
  }
  header.append(title);

  if (typeof score === "number" && Number.isFinite(score)) {
    const badge = el("span", "score", score.toFixed(4));
    badge.title = "Similarity score";
    header.append(badge);
  }

  card.append(header);

  const source = article && article.FeedTitle ? article.FeedTitle : "Unknown feed";
  card.append(el("p", "meta", `${source} · ${formatDate(article ? article.Published : null)}`));

  if (article && article.Description) {
    card.append(el("p", "description", article.Description));
  }

  if (article && article.ID) {
    card.append(el("p", "article-id", article.ID));
  }

  return card;
}

// renderResults renders the response and returns the number of cards shown.
function renderResults(items, isSearch) {
  const cards = [];

  for (const item of items) {
    if (isSearch) {
      // Search responses wrap each article in {Article, Score}.
      if (!item || !item.Article) continue;
      cards.push(articleCard(item.Article, item.Score));
    } else {
      cards.push(articleCard(item, null));
    }
  }

  resultsEl.replaceChildren(...cards);

  if (cards.length === 0) {
    resultsEl.append(el("div", "notice",
      isSearch ? "No matching articles found. Try a different query." : "No articles found."));
  }

  return cards.length;
}

function showRaw(data) {
  if (data === null || data === undefined) {
    rawContainer.hidden = true;
    return;
  }

  rawJson.textContent = JSON.stringify(data, null, 2);
  rawContainer.hidden = false;
}

function showError(title, detail) {
  resultsEl.replaceChildren();
  rawContainer.hidden = true;

  const box = el("div", "notice error");
  box.append(el("strong", "", title));
  if (detail) box.append(el("p", "", detail));
  resultsEl.append(box);

  setStatus(title, "error");
}

async function runRequest(event) {
  event.preventDefault();

  const config = ENDPOINTS[currentEndpoint()];

  if (config.search && queryInput.value.trim() === "") {
    setStatus("Enter a search query first.", "error");
    queryInput.focus();
    return;
  }

  // Abort an in-flight request before starting the next one.
  if (pendingController !== null) pendingController.abort();
  const controller = new AbortController();
  pendingController = controller;
  const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);

  const url = buildRequest();
  resultsEl.replaceChildren();
  rawContainer.hidden = true;
  setLoading(true);
  setStatus(`Loading ${url} …`, "loading");

  try {
    const response = await fetch(url, {
      headers: { Accept: "application/json" },
      signal: controller.signal,
    });
    const body = await response.text();

    let data = null;
    try {
      data = body === "" ? null : JSON.parse(body);
    } catch (_) {
      data = null;
    }

    if (!response.ok) {
      showError(`Request failed: HTTP ${response.status}`, body || response.statusText);
      return;
    }

    const items = Array.isArray(data) ? data : [];
    const shown = renderResults(items, config.search);
    const label = shown === 1 ? "result" : "results";
    setStatus(`${response.status} ${response.statusText} · ${shown} ${label}`, "ok");
    showRaw(data);
  } catch (error) {
    // A superseded request must not overwrite the status of the newer one.
    if (pendingController !== controller) return;

    if (error.name === "AbortError") {
      showError("Request timed out", `No response within ${REQUEST_TIMEOUT_MS / 1000} seconds.`);
    } else {
      showError("Network error", String(error.message || error));
    }
  } finally {
    if (pendingController === controller) {
      clearTimeout(timeout);
      pendingController = null;
      setLoading(false);
    }
  }
}

endpointSelect.addEventListener("change", () => {
  syncEndpointFields();
  savePrefs();
});

limitInput.addEventListener("input", () => {
  updatePreview();
  savePrefs();
});

queryInput.addEventListener("input", updatePreview);

form.addEventListener("submit", runRequest);

restorePrefs();
syncEndpointFields();
