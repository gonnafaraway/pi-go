"use strict";

const get = id => document.getElementById(id);
const form = document.querySelector("form");
const main = document.querySelector("main");
const promptBox = get("prompt");
const submit = get("submit");
const tools = get("tools");
const model = get("model");
const statusLine = get("status");
let request;

async function api(path, body, signal) {
  const response = await fetch("/api/" + path, {
    method: body ? "POST" : "GET",
    headers: {
      "Authorization": "Bearer " + localStorage.getItem("pi.sign-in"),
      "Content-Type": "application/json",
    },
    body: body && JSON.stringify(body),
    signal,
    redirect: "error",
  });
  if (!response.ok) {
    throw new Error(response.status === 409 ? "Pi is still finishing the last request." : "Unable to open the local workspace.");
  }
  return response;
}

function message(role, text) {
  get("welcome").hidden = true;
  const article = document.createElement("article");
  article.className = role;
  const label = document.createElement("strong");
  label.textContent = role === "user" ? "YOU" : "PI";
  const content = document.createElement("div");
  content.textContent = text;
  article.append(label, content);
  get("messages").append(article);
  main.scrollTop = main.scrollHeight;
  return content;
}

async function load(reset = false) {
  submit.disabled = true;
  get("new").disabled = true;
  try {
    if (reset) await api("new", {});
    const { directory, messages } = await (await api("history")).json();
    get("directory").textContent = directory;
    get("messages").replaceChildren();
    get("welcome").hidden = false;
    for (const row of messages) message(row.role, row.text);
    statusLine.textContent = directory;
    submit.disabled = false;
    promptBox.focus();
  } catch (error) {
    statusLine.textContent = error.message;
  } finally {
    get("new").disabled = false;
  }
}

async function answer(response, content) {
  const stream = response.body.pipeThrough(new TextDecoderStream());
  let pending = "";
  for await (const chunk of stream) {
    const lines = (pending + chunk).split("\n");
    pending = lines.pop();
    for (const line of lines) {
      const event = JSON.parse(line);
      if (event.kind === "error") throw new Error(event.text);
      if (event.kind === "tool") statusLine.textContent = "Running " + event.text + "…";
      if (event.kind === "text") {
        const follow = main.scrollHeight - main.clientHeight - main.scrollTop < 80;
        content.append(document.createTextNode(event.text));
        if (follow) main.scrollTop = main.scrollHeight;
      }
      if (event.kind === "done") return;
    }
  }
  throw new Error("The response was interrupted.");
}

form.addEventListener("submit", async event => {
  event.preventDefault();
  if (request) return request.abort();
  const prompt = promptBox.value.trim();
  if (!prompt) return;
  request = new AbortController();
  message("user", prompt);
  const content = message("assistant", "");
  promptBox.value = "";
  promptBox.required = false;
  submit.textContent = "Stop";
  statusLine.textContent = "Waiting for the model…";
  get("new").disabled = model.disabled = tools.disabled = true;
  try {
    const body = { prompt, model: model.value.trim(), tools: tools.checked };
    await answer(await api("prompt", body, request.signal), content);
    statusLine.textContent = get("directory").textContent;
  } catch (error) {
    const reason = request.signal.aborted ? "Stopped" : error.message;
    if (!content.textContent) content.textContent = reason;
    statusLine.textContent = reason;
  } finally {
    request = undefined;
    submit.textContent = "Send ↑";
    promptBox.required = true;
    get("new").disabled = model.disabled = tools.disabled = false;
    promptBox.focus();
  }
});

tools.addEventListener("change", () => {
  if (tools.checked) {
    tools.checked = confirm("Allow the model to read and edit files and run shell commands with your account permissions? Only enable this for trusted projects.");
  }
});
get("new").addEventListener("click", () => {
  tools.checked = false;
  load(true);
});
for (const item of document.querySelectorAll(".suggestions button")) {
  item.addEventListener("click", () => {
    promptBox.value = item.textContent + ": ";
    promptBox.focus();
  });
}
promptBox.addEventListener("keydown", event => {
  if (event.key === "Enter" && !event.shiftKey && !event.isComposing && !submit.disabled) {
    event.preventDefault();
    form.requestSubmit();
  }
});
load();
