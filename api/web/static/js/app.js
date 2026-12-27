"use strict";

// Configuration for the API endpoints exposed by the server.
//
// kind selects how a successful response is rendered: "articles" renders a
// list of articles, "search" expects {Article, Score} pairs, and "summary"
// renders the digest object returned by GET /summary.
const ENDPOINTS = {
  "/articles": {
    kind: "articles",
    limitParam: "count",
    limitLabel: "Count",
    limitHint: "Number of articles to return (default 10).",
  },
  "/articles/recent": {
    kind: "articles",
    limitParam: "limit",
    limitLabel: "Limit",
    limitHint: "Number of recent articles to return (default 10).",
  },
  "/search": {
    kind: "search",
    queryParam: "q",
    queryLabel: "Search query",
    queryPlaceholder: "e.g. football championship",
    queryHint: "Sent as the q parameter.",
    queryRequired: true,
    limitParam: "limit",
    limitLabel: "Limit",
    limitHint: "Maximum number of matches to return (default 10).",
  },
  "/summary": {
    kind: "summary",
    queryParam: "prompt",
    queryLabel: "Focus topic (optional)",
    queryPlaceholder: "e.g. football",
    queryHint: "Sent as the prompt parameter. Leave empty to summarize the most recent articles.",
    queryRequired: false,
    limitParam: "count",
    limitLabel: "Count",
    limitHint: "Number of articles to summarize (default 10, max 20).",
    limitMax: 20,
    // Summaries run the local LLM and can take a minute or more on CPU.
    timeoutMs: 300000,
  },
};

const STORAGE_KEY = "go-news-explorer";
const DEFAULT_TIMEOUT_MS = 35000;

const form = document.getElementById("request-form");
const endpointSelect = document.getElementById("endpoint");
const queryField = document.getElementById("query-field");
const queryInput = document.getElementById("query");
const queryLabel = document.getElementById("query-label");
const queryHint = document.getElementById("query-hint");
const queryRequiredMarker = document.getElementById("query-required");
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

  if (config.queryParam) {
    const query = queryInput.value.trim();
    if (query !== "") params.set(config.queryParam, query);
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

  const hasQuery = Boolean(config.queryParam);
  queryField.hidden = !hasQuery;
  queryInput.required = Boolean(config.queryRequired);
  queryInput.placeholder = config.queryPlaceholder || "";
  queryLabel.textContent = config.queryLabel || "Query";
  queryHint.textContent = config.queryHint || "";
  queryRequiredMarker.hidden = !config.queryRequired;

  limitInput.max = config.limitMax ? String(config.limitMax) : "";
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

// renderSummary renders the digest object returned by GET /summary. It returns
// false when the payload does not contain a summary.
function renderSummary(data) {
  resultsEl.replaceChildren();

  if (!data || typeof data.summary !== "string" || data.summary.trim() === "") {
    resultsEl.append(el("div", "notice error", "The response did not contain a summary."));
    return false;
  }

  const card = el("article", "card");

  const header = el("div", "card-header");
  header.append(el("h3", "card-title", "Summary"));
  if (Number.isInteger(data.article_count)) {
    const noun = data.article_count === 1 ? "article" : "articles";
    const badge = el("span", "score", `${data.article_count} ${noun}`);
    badge.title = "Articles summarized";
    header.append(badge);
  }
  card.append(header);

  const meta = [];
  if (Number.isInteger(data.article_count)) {
    meta.push(`${data.article_count} ${data.article_count === 1 ? "article" : "articles"}`);
  }
  if (data.focus_topic) meta.push(`topic: ${data.focus_topic}`);
  if (data.generated_at) meta.push(`generated ${formatDate(data.generated_at)}`);
  if (meta.length > 0) card.append(el("p", "meta", meta.join(" · ")));

  // The model separates paragraphs with blank lines; single newlines inside a
  // paragraph are preserved by the .summary-text white-space rule.
  for (const paragraph of data.summary.split(/\n\s*\n/)) {
    const text = paragraph.trim();
    if (text !== "") card.append(el("p", "summary-text", text));
  }

  resultsEl.append(card);
  return true;
}

// showSummaryResponse renders a /summary payload and updates the status line.
function showSummaryResponse(response, data) {
  if (!renderSummary(data)) {
    setStatus(`${response.status} ${response.statusText} · unexpected response body`, "error");
  } else {
    const count = Number.isInteger(data.article_count) ? data.article_count : 0;
    const label = count === 1 ? "article" : "articles";
    setStatus(`${response.status} ${response.statusText} · summary of ${count} ${label}`, "ok");
  }

  showRaw(data);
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

  if (config.queryRequired && queryInput.value.trim() === "") {
    setStatus("Enter a search query first.", "error");
    queryInput.focus();
    return;
  }

  // Abort an in-flight request before starting the next one.
  if (pendingController !== null) pendingController.abort();
  const controller = new AbortController();
  pendingController = controller;
  const timeoutMs = config.timeoutMs || DEFAULT_TIMEOUT_MS;
  const timeout = setTimeout(() => controller.abort(), timeoutMs);

  const url = buildRequest();
  resultsEl.replaceChildren();
  rawContainer.hidden = true;
  setLoading(true);
  setStatus(
    config.kind === "summary" ? `Generating summary via ${url} …` : `Loading ${url} …`,
    "loading"
  );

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

    if (config.kind === "summary") {
      showSummaryResponse(response, data);
      return;
    }

    const items = Array.isArray(data) ? data : [];
    const shown = renderResults(items, config.kind === "search");
    const label = shown === 1 ? "result" : "results";
    setStatus(`${response.status} ${response.statusText} · ${shown} ${label}`, "ok");
    showRaw(data);
  } catch (error) {
    // A superseded request must not overwrite the status of the newer one.
    if (pendingController !== controller) return;

    if (error.name === "AbortError") {
      showError("Request timed out", `No response within ${timeoutMs / 1000} seconds.`);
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
