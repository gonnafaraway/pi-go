(async (defs, initial, code) => {
  const values = Object.assign(Object.create(null), initial);
  const output = [], logs = [], methods = Object.create(null);
  const stop = Symbol(), encode = JSON.stringify, parse = JSON.parse;
  const changes = new Set();
  let  size = 0, calls = 0;
  function count(n) {
    size += n;
    if (size > 16777216 || ++calls > 100000) throw Error("output limit exceeded");
  }
  const format = v => typeof v === "string" ? v : encode(v) ?? String(v);
  function text(v) {
    const value = format(v);
    count(value.length);
    output.push({type:"text", text:value});
  }
  function image(v) {
    const url = v?.type === "image" ? "data:"+v.mimeType+";base64,"+v.data : v?.image_url ?? v;
    const match = /^data:(image\/(?:png|jpeg|webp|gif));base64,([A-Za-z0-9+/]+=*)$/.exec(url);
    if (!match) throw Error("expected base64 image");
    count(match[2].length);
    output.push({type:"image", mimeType:match[1], data:match[2]});
  }
  function log(...args) {
    const line = args.map(format).join(" ");
    count(line.length);
    logs.push(line);
  }
  for (const {name} of defs ?? []) {
    methods[name.replace(/[^\w$]/g,"_")] = async (args = {}) => {
      const response = parse(invoke(name, encode(args)));
      if (response.error) throw Error(response.error);
      return response.result;
    };
  }
  const clean = s => s.toLowerCase().replace(/[^a-z0-9]/g,"");
  const tools = new Proxy(methods,{get(obj,key){
    if (key in obj || typeof key !== "string") return obj[key];
    const matches = Object.keys(obj).filter(k=>clean(k)===clean(key));
    if(matches.length === 1) return obj[matches[0]];
  }});
  const ALL_TOOLS = (defs ?? []).map(({name,description})=>({name,description}));
  const describeTool = async name => defs?.find(d=>d.name===name);
  const searchTools = async (query,{limit=8,namespace=""}={}) => JSON.parse(rankTools(String(query),String(namespace),String(limit))).map(({name,description})=>({name,description}));
  const describeNamespace = async namespace => searchTools("",{namespace,limit:ALL_TOOLS.length});
  Object.assign(globalThis, {tools,ALL_TOOLS,text,image,describeTool,searchTools,describeNamespace,
    api:async (...names)=>text(names.length ? await Promise.all(names.map(async name=>(await describeTool(name))??await describeNamespace(name))) : ALL_TOOLS),
    console:{log,info:log,warn:log,error:log,debug:log},exit:()=>{throw stop},
    store:(k,v)=>{
      if(typeof k !== "string") throw Error("expected a string key");
      if(v === undefined) delete values[k];
      else {
        const data = encode(v);
        if(data.length > 262144) throw Error("value exceeds store limit");
        values[k] = parse(data);
      }
      changes.add(k);
    },
    load:k=>Object.hasOwn(values,k)?parse(encode(values[k])):undefined});
  try {
    const AsyncFunction = (async()=>{}).constructor;
    const result = await new AsyncFunction(code)();
    if (result !== undefined) text(result);
  } catch (e) {
    if (e !== stop) return encode({error:String(e)||"script error"});
  }
  if(logs.length) text("<console_output>\n"+logs.join("\n")+"\n</console_output>");
  if(encode(values).length>1048576) throw Error("store limit exceeded");
  const delta = {set:Object.create(null),delete:[]};
  for(const key of changes) {
    if(Object.hasOwn(values,key)) delta.set[key] = values[key];
    else delta.delete.push(key);
  }
  return encode({output,state:changes.size ? delta : null});
})
