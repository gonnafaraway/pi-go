(function (loadModule) {
  const hooks = Object.create(null),
    tools = new Map(),
    commands = new Map(),
    providers = new Map(),
    virtualModels = new Map(),
    notes = [];
  for (const name of [
    "project_trust",
    "resources_discover",
    "mcp_servers_change",
    "input",
    "tool_call",
    "tool_result",
    "agent_start",
    "agent_end",
    "agent_settled",
    "turn_start",
    "turn_end",
    "message_start",
    "message_update",
    "message_end",
    "tool_execution_start",
    "tool_execution_end",
    "tool_execution_update",
    "session_start",
    "session_shutdown",
    "session_before_switch",
    "session_before_fork",
    "session_before_tree",
    "session_tree",
  ])
    hooks[name] = [];
  const primitive =
    (type) =>
    (opts = {}) => ({ ...opts, type });
  const Type = {
    String: primitive("string"),
    Boolean: primitive("boolean"),
    Number: primitive("number"),
    Integer: primitive("integer"),
    Literal: (value) => ({ const: value }),
    Union: (items) => ({ anyOf: items }),
    Optional: (item) => ({ ...item, __optional: true }),
    Array: (items, opts = {}) => ({ ...opts, type: "array", items }),
    Object: (fields, opts = {}) => {
      const properties = {},
        required = [];
      for (const [key, field] of Object.entries(fields)) {
        const { __optional, ...schema } = field;
        properties[key] = schema;
        if (!__optional) required.push(key);
      }
      return { ...opts, type: "object", properties, required };
    },
  };
  const api = { Type, defineTool: (tool) => tool };
  let activeCatalog;
  async function fetch(url, options = {}) {
    if (!activeCatalog || !globalThis.__piModelFetch)
      throw Error("fetch is only available during online catalog refresh");
    if ((options.method ?? "GET").toUpperCase() !== "GET" || options.body != null)
      throw Error("Model discovery requires GET");
    const response = JSON.parse(
      globalThis.__piModelFetch(activeCatalog, String(url), JSON.stringify(options.headers ?? {})),
    );
    if (response.error) throw Error(response.error);
    const { status, body } = response;
    return {
      status,
      ok: status >= 200 && status < 300,
      text: async () => body,
      json: async () => JSON.parse(body),
    };
  }
  const join = globalThis.__piPathJoin;
  const dirname = globalThis.__piDirname;
  const fileURLToPath = globalThis.__piFileURLToPath;
  delete globalThis.__piPathJoin;
  delete globalThis.__piDirname;
  delete globalThis.__piFileURLToPath;
  const require = (name) => {
    if (name === "node:path" || name === "path") return { join, dirname };
    if (name === "node:url" || name === "url") {
      return {
        fileURLToPath(url) {
          const path = fileURLToPath(url);
          if (!path) throw Error("Expected an absolute local file URL");
          return path;
        },
      };
    }
    if (
      [
        "@earendil-works/pi-ai",
        "@earendil-works/pi-coding-agent",
        "@mariozechner/pi-ai",
        "@mariozechner/pi-coding-agent",
        "@sinclair/typebox",
        "typebox",
      ].includes(name)
    )
      return api;
    throw Error("Unsupported extension import: " + name);
  };
  const module = { exports: {} },
    exports = module.exports;
  const bridge = globalThis.__piSession;
  delete globalThis.__piSession;
  function session(method, args = {}) {
    const reply = JSON.parse(bridge(method, JSON.stringify(args)));
    if (reply.error) throw Error(reply.error);
    return reply.value;
  }
  const sessionManager = {
    getCwd: () => session("getCwd"),
    getSessionDir: () => session("getSessionDir"),
    getSessionId: () => session("getSessionId"),
    getSessionFile: () => session("getSessionFile") || undefined,
    getHeader: () => session("getHeader"),
    getLeafId: () => session("getLeafId"),
    getLeafEntry: () => session("getLeafEntry") ?? undefined,
    getEntries: () => session("getEntries"),
    getEntry: (id) => session("getEntry", { id }) ?? undefined,
    getLabel: (id) => session("getLabel", { id }) || undefined,
    getBranch: (id) => session("getBranch", { id }),
    getTree: () => session("getTree"),
    getSessionName: () => session("getSessionName") || undefined,
  };
  let changedModels = false;
  const virtualKey = (provider, id) => JSON.stringify([provider, id]);
  const levels = ["off", "minimal", "low", "medium", "high", "xhigh", "max"];
  const pi = {
    registerMcpServer(name, config) {
      const exposure = (value) => (value === "codemode-deferred" ? "codemode" : value);
      const data = { ...config, exposure: exposure(config?.exposure) };
      if (config?.toolExposure && typeof config.toolExposure === "object" && !Array.isArray(config.toolExposure)) {
        data.toolExposure = Object.fromEntries(
          Object.entries(config.toolExposure).map(([key, value]) => [key, exposure(value)]),
        );
      }
      session("registerMcpServer", { name, data });
    },
    unregisterMcpServer(name) {
      session("unregisterMcpServer", { name });
    },
    getMcpServers() {
      return session("getMcpServers");
    },
    appendEntry(customType, data) {
      session("appendEntry", { customType, data });
    },
    getSessionName: sessionManager.getSessionName,
    setSessionName(name) {
      session("setSessionName", { name });
    },
    setLabel(id, label) {
      session("setLabel", { id, label });
    },
    registerVirtualModel(definition) {
      const { provider, id, name, input = ["text", "image"], thinkingLevels = ["off"],
        contextWindow = 0, maxTokens = 0 } = definition;
      if ([provider, id, name].some((s) => typeof s !== "string" || !s.trim()) ||
          typeof definition.route !== "function" || !Array.isArray(thinkingLevels) ||
          thinkingLevels.some((level) => !levels.includes(level)) ||
          !Array.isArray(input) || input.some((kind) => !["text", "image"].includes(kind)) ||
          [contextWindow, maxTokens].some((n) => !Number.isSafeInteger(n) || n < 0))
        throw Error("Invalid virtual model " + provider + "/" + id);
      const thinkingLevelMap = {};
      for (const level of levels) thinkingLevelMap[level] = thinkingLevels.includes(level) ? level : null;
      const model = { provider, id, name, input, contextWindow, maxTokens, thinkingLevelMap,
        api: "pi-virtual", type: "chat", reasoning: thinkingLevels.some((level) => level !== "off") };
      virtualModels.set(virtualKey(provider, id), { model, definition });
      changedModels = true;
    },
    unregisterVirtualModel(provider, id) {
      if (virtualModels.delete(virtualKey(provider, id))) changedModels = true;
    },
    registerProvider(id, spec) {
      if (spec === undefined && id && typeof id === "object") {
        spec = id;
        id = spec.id;
      }
      if (typeof id !== "string" || !id.trim() || !spec || typeof spec !== "object")
        throw Error("Invalid extension provider");
      if (spec.oauth || spec.streamSimple || spec.fetchModels || spec.authHeader === false)
        throw Error("Provider requires unsupported transport or authentication hooks: " + id);
      providers.set(id, spec);
    },
    unregisterProvider(id) {
      providers.delete(id);
    },
    registerCommand(name, spec) {
      if (
        typeof name !== "string" ||
        !name ||
        /[\s/]/.test(name) ||
        typeof spec?.handler !== "function" ||
        commands.has(name)
      )
        throw Error("Invalid or duplicate extension command");
      commands.set(name, spec);
    },
    registerTool(tool) {
      if (!tool.name || !tool.parameters || typeof tool.execute !== "function" || tools.has(tool.name))
        throw Error("Invalid or duplicate extension tool");
      tools.set(tool.name, tool);
    },
    on(name, fn) {
      if (!Object.hasOwn(hooks, name)) throw Error("Unsupported extension event: " + name);
      hooks[name].push(fn);
    },
  };
  const sendUI = globalThis.__piUI;
  delete globalThis.__piUI;
  function ask(method, fields) {
    if (!ctx.hasUI) return undefined;
    return JSON.parse(sendUI(method, JSON.stringify(fields))) ?? undefined;
  }
  const models = (action, kind, provider, id, fields) =>
    session("models", { data: { action, kind, provider, id, ...fields } }) ?? undefined;
  const findOfType = (kind, provider, id) => models("find", kind, provider, id);
  async function infer(kind, model, input, options = {}) {
    const { provider, id } = model;
    try {
      if (options.signal?.aborted) throw Error("Request aborted");
      return models("request", kind, provider, id, { input, options: {
        sessionId: options.sessionId, size: options.size, aspectRatio: options.aspectRatio, metadata: options.metadata
      }});
    } catch (error) {
      return { provider, model: id, api: model.api, timestamp: Date.now(),
        stopReason: options.signal?.aborted ? "aborted" : "error", errorMessage: String(error),
        ...(kind === "image" ? { output: [] } : { answers: {} }) };
    }
  }
  const ctx = {
    hasUI: false,
    sessionManager,
    get model() { return models("current"); },
    modelRegistry: {
      find: (provider, id) => findOfType("chat", provider, id),
      findOfType,
      getModelOfType: findOfType,
      getModelsOfType: (kind, provider) => models("list", kind, provider) ?? [],
      getAvailableOfType: async (kind, provider) => models("available", kind, provider) ?? [],
      getAll: () => models("list", "chat") ?? [],
      getAvailable: () => models("available", "chat") ?? [],
      hasConfiguredAuth: (model) => !!models("configured", model.type, model.provider),
      classify: (model, input, options) => infer("classifier", model, input, options),
      generateImages: (model, input, options) => infer("image", model, input, options),
    },
    ui: {
      notify(message, notifyType = "info") {
        if (ctx.hasUI) ask("notify", { message: String(message), notifyType });
        else notes.push(String(message));
      },
      select: async (title, options, opts) => ask("select", { title, options, timeout: opts?.timeout }),
      confirm: async (title, message, opts) =>
        ask("confirm", { title, message, timeout: opts?.timeout }) === true,
      input: async (title, placeholder, opts) => ask("input", { title, placeholder, timeout: opts?.timeout }),
      editor: async (title, prefill) => ask("editor", { title, prefill }),
      setStatus: (statusKey, statusText) => ask("setStatus", { statusKey, statusText }),
      setTitle: (title) => ask("setTitle", { title }),
      setEditorText: (text) => ask("set_editor_text", { text }),
      setWidget: (widgetKey, lines, opts) =>
        ask("setWidget", {
          widgetKey,
          widgetLines: Array.isArray(lines) ? lines : undefined,
          widgetPlacement: opts?.placement,
        }),
    },
  };
  loadModule(module, exports, require, fetch);
  const factory = module.exports.default || module.exports;
  return async function (raw) {
    const e = JSON.parse(raw);
    ctx.cwd = e.cwd;
    ctx.hasUI = e.hasUI === true;
    delete e.hasUI;
    notes.length = 0;
    let result;
    const updates = [];
    if (e.type === "init") {
      await factory(pi);
      result = {
        tools: Array.from(tools.values(), (tool) => ({
          name: tool.name,
          description: tool.description,
          parameters: tool.parameters,
          promptSnippet: tool.promptSnippet,
          promptGuidelines: tool.promptGuidelines,
          constrainedSampling: tool.constrainedSampling,
        })),
        commands: Array.from(commands, ([name, spec]) => ({ name, description: spec.description || "" })),
        events: Object.keys(hooks).filter((name) => hooks[name].length),
        catalogs: Array.from(providers.keys()).filter((id) => typeof providers.get(id).refreshModels === "function"),
      };
    } else if (e.type === "route") {
      const { model, reason, state } = e.request;
      const entry = virtualModels.get(virtualKey(model.provider, model.id));
      if (!entry) throw Error("Virtual model is no longer registered");
      const route = await entry.definition.route(e.request, { ...ctx, model });
      result = {
        model: { provider: route.model.provider, id: route.model.id },
        thinkingLevel: route.thinkingLevel,
        state: reason !== "direct" && route.state !== state ? route.state : undefined,
      };
    } else if (e.type === "providers") {
      result = [];
      for (const [id, spec] of providers) {
        const { api, apiKey, baseUrl, headers } = spec;
        let models = spec.models;
        if (typeof spec.refreshModels === "function") {
          let published;
          const context = {
            baseUrl,
            allowNetwork: e.allowNetwork,
            stored: Object.prototype.hasOwnProperty.call(e.stored, id) ? e.stored[id] : undefined,
            signal: { aborted: false },
            publish: async (publication) => {
              if (publication.persist !== undefined) {
                if (!globalThis.__piPublishCatalog?.(id, JSON.stringify(publication.persist))) return false;
              }
              if (publication.update) publication.update();
              published = spec.getModels?.();
              return true;
            },
          };
          activeCatalog = baseUrl;
          try {
            const refreshed = await spec.refreshModels(context);
            if (refreshed !== undefined && !Array.isArray(refreshed))
              throw Error("Expected an array of models");
            models = refreshed ?? published ?? spec.getModels?.() ?? models;
          } finally {
            activeCatalog = undefined;
          }
        } else if (typeof spec.getModels === "function") {
          models = spec.getModels();
        }
        let recommendation;
        try {
          const value = spec.getDefaultModelId?.();
          if (typeof value === "string" && value.trim()) recommendation = value;
        } catch {}
        result.push({ id, api, apiKey, baseUrl, headers, models, recommendation });
      }
    } else if (e.type === "resources_discover") {
      result = { skillPaths: [], promptPaths: [], themePaths: [] };
      for (const hook of [...hooks.resources_discover]) {
        try {
          const paths = await hook(e, ctx);
          for (const key of Object.keys(result)) {
            if (paths?.[key] === undefined) continue;
            if (!Array.isArray(paths[key]) || paths[key].some((item) => typeof item !== "string"))
              throw Error("Expected paths in " + key);
            result[key].push(...paths[key]);
          }
        } catch (error) {
          notes.push("resources_discover error: " + String(error));
        }
      }
    } else if (e.type === "project_trust") {
      const { select, confirm, input, notify } = ctx.ui;
      const trustContext = { cwd: e.cwd, mode: e.mode, hasUI: ctx.hasUI, ui: { select, confirm, input, notify } };
      for (const hook of [...hooks.project_trust]) {
        try {
          const decision = await hook({ type: e.type, cwd: e.cwd }, trustContext);
          if (decision?.trusted === "yes" || decision?.trusted === "no") {
            result = { trusted: decision.trusted, remember: decision.remember === true };
            break;
          }
        } catch (error) {
          notes.push("project_trust error: " + String(error));
        }
      }
    } else if (e.type.startsWith("session_")) {
      for (const hook of [...hooks[e.type]]) {
        try {
          const decision = await hook(e, ctx);
          if (decision && e.type.startsWith("session_before_")) {
            result = decision;
            if (decision.cancel === true) break;
          }
        } catch (error) {
          notes.push(e.type + " error: " + String(error));
        }
      }
    } else if (e.type === "command") {
      await commands.get(e.name).handler(e.args, ctx);
    } else if (e.type === "execute") {
      const onUpdate = (partial) => updates.push(JSON.parse(JSON.stringify(partial)));
      result = await tools.get(e.toolName).execute(e.toolCallId, e.input, { aborted: false }, onUpdate, ctx);
    } else {
      for (const hook of hooks[e.type]) {
        const value = await hook(e, ctx);
        if (!value) continue;
        if (e.type === "tool_result") {
          if (value.content !== undefined) {
            e.content = value.content;
            if (value.structuredContent === undefined) delete e.structuredContent;
          }
          if (value.structuredContent !== undefined) e.structuredContent = value.structuredContent;
          if (value.isError !== undefined) e.isError = value.isError;
          result = { content: e.content, structuredContent: e.structuredContent, isError: e.isError };
          continue;
        }
        if (value.block || value.action === "handled") {
          result = value;
          break;
        }
        if (value.action === "transform") {
          e.text = value.text;
          result = value;
        }
        if (value.content) {
          e.content = value.content;
          result = value;
        }
      }
    }
    const models = changedModels ? Array.from(virtualModels.values(), (entry) => entry.model) : undefined;
    changedModels = false;
    return JSON.stringify({ result, notes, updates, models });
  };
})(function (module, exports, require, fetch) {
  /* PI_EXTENSION_BUNDLE */
});
