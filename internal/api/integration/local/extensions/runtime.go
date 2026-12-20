// Package extensions loads explicitly requested Pi modules in a Go-hosted JS VM.
package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
)

// The bridge only exchanges JSON with Go. No Node globals or host filesystem
// objects are installed in the VM.
const prelude = `(function(){
 const hooks=Object.create(null),tools=new Map(),commands=new Map(),providers=new Map(),notes=[];
 for(const name of ["project_trust","input","tool_call","tool_result","agent_start","agent_end","agent_settled","turn_start","turn_end","message_start","message_update","message_end","tool_execution_start","tool_execution_end","tool_execution_update","session_start","session_shutdown"])hooks[name]=[];
 const primitive=type=>(opts={})=>({...opts,type});
 const Type={
  String:primitive("string"),Boolean:primitive("boolean"),Number:primitive("number"),Integer:primitive("integer"),
  Literal:value=>({const:value}),Union:items=>({anyOf:items}),
  Optional:item=>({...item,__optional:true}),
  Array:(items,opts={})=>({...opts,type:"array",items}),
  Object:(fields,opts={})=>{
   const properties={},required=[];
   for(const [key,field] of Object.entries(fields)){
    const {__optional,...schema}=field;
    properties[key]=schema;
    if(!__optional)required.push(key);
   }
   return {...opts,type:"object",properties,required};
  }
 };
 const api={Type,defineTool:tool=>tool};
 const require=name=>{
  if(["@earendil-works/pi-ai","@earendil-works/pi-coding-agent","@mariozechner/pi-ai","@mariozechner/pi-coding-agent","@sinclair/typebox","typebox"].includes(name))return api;
  throw Error("Unsupported extension import: "+name);
 };
 const module={exports:{}},exports=module.exports;
 const bridge=globalThis.__piSession;
 delete globalThis.__piSession;
 function session(method,args={}){
  const reply=JSON.parse(bridge(method,JSON.stringify(args)));
  if(reply.error)throw Error(reply.error);
  return reply.value;
 }
 const sessionManager={
  getCwd:()=>session("getCwd"),
  getSessionDir:()=>session("getSessionDir"),
  getSessionId:()=>session("getSessionId"),
  getSessionFile:()=>session("getSessionFile")||undefined,
  getHeader:()=>session("getHeader"),
  getLeafId:()=>session("getLeafId"),
  getLeafEntry:()=>session("getLeafEntry")??undefined,
  getEntries:()=>session("getEntries"),
  getEntry:id=>session("getEntry",{id})??undefined,
  getLabel:id=>session("getLabel",{id})||undefined,
  getBranch:id=>session("getBranch",{id}),
  getTree:()=>session("getTree"),
  getSessionName:()=>session("getSessionName")||undefined,
 };
 const pi={
  appendEntry(customType,data){session("appendEntry",{customType,data})},
  getSessionName:sessionManager.getSessionName,
  setSessionName(name){session("setSessionName",{name})},
  setLabel(id,label){session("setLabel",{id,label})},
  registerProvider(id,spec){
   if(typeof id!=="string"||!id.trim()||!spec||typeof spec!=="object")throw Error("Invalid extension provider");
   if(spec.oauth||spec.streamSimple||spec.refreshModels||spec.fetchModels||spec.authHeader===false)
    throw Error("Provider requires unsupported transport or authentication hooks: "+id);
   providers.set(id,spec);
  },
  unregisterProvider(id){providers.delete(id)},
  registerCommand(name,spec){
   if(typeof name!=="string"||!name||/[\s/]/.test(name)||typeof spec?.handler!=="function"||commands.has(name))throw Error("Invalid or duplicate extension command");
   commands.set(name,spec);
  },
  registerTool(tool){
   if(!tool.name||!tool.parameters||typeof tool.execute!=="function"||tools.has(tool.name))throw Error("Invalid or duplicate extension tool");
   tools.set(tool.name,tool);
  },
  on(name,fn){if(!Object.hasOwn(hooks,name))throw Error("Unsupported extension event: "+name);hooks[name].push(fn)}
 };
 const sendUI=globalThis.__piUI;
 delete globalThis.__piUI;
 function ask(method,fields){
  if(!ctx.hasUI)return undefined;
  return JSON.parse(sendUI(method,JSON.stringify(fields)))??undefined;
 }
 const ctx={hasUI:false,sessionManager,ui:{
  notify(message,notifyType="info"){
   if(ctx.hasUI)ask("notify",{message:String(message),notifyType});
   else notes.push(String(message));
  },
  select:async(title,options,opts)=>ask("select",{title,options,timeout:opts?.timeout}),
  confirm:async(title,message,opts)=>ask("confirm",{title,message,timeout:opts?.timeout})===true,
  input:async(title,placeholder,opts)=>ask("input",{title,placeholder,timeout:opts?.timeout}),
  editor:async(title,prefill)=>ask("editor",{title,prefill}),
  setStatus:(statusKey,statusText)=>ask("setStatus",{statusKey,statusText}),
  setTitle:title=>ask("setTitle",{title}),
  setEditorText:text=>ask("set_editor_text",{text}),
  setWidget:(widgetKey,lines,opts)=>ask("setWidget",{widgetKey,widgetLines:Array.isArray(lines)?lines:undefined,widgetPlacement:opts?.placement})
 }};
 `

const postlude = `
 const factory=module.exports.default||module.exports;
 return async function(raw){
  const e=JSON.parse(raw);
  ctx.cwd=e.cwd;
  ctx.hasUI=e.hasUI===true;
  delete e.hasUI;
  notes.length=0;
  let result;
  const updates=[];
  if(e.type==="init"){
   await factory(pi);
   const registered=Array.from(providers,([id,spec])=>{
    let recommendation;
    try{
     const value=spec.getDefaultModelId?.();
     if(typeof value==="string"&&value.trim())recommendation=value;
    }catch{}
    const {api,apiKey,baseUrl,headers,models}=spec;
    return {id,api,apiKey,baseUrl,headers,models,recommendation};
   });
   result={providers:registered,tools:Array.from(tools.values(),({name,description,parameters})=>({name,description,parameters})),
    commands:Array.from(commands,([name,spec])=>({name,description:spec.description||""})),
    events:Object.keys(hooks).filter(name=>hooks[name].length)};
  }else if(e.type==="project_trust"){
   const trustContext={...ctx,mode:e.mode,ui:{...ctx.ui,select:async()=>undefined,confirm:async()=>false,input:async()=>undefined}};
   for(const hook of [...hooks.project_trust]){
    try{
     const decision=await hook({type:e.type,cwd:e.cwd},trustContext);
     if(decision?.trusted==="yes"||decision?.trusted==="no"){
      result={trusted:decision.trusted,remember:decision.remember===true};
      break;
     }
    }catch(error){notes.push("project_trust error: "+String(error))}
   }
  }else if(e.type==="command"){
   await commands.get(e.name).handler(e.args,ctx);
  }else if(e.type==="execute"){
   const onUpdate=partial=>updates.push(JSON.parse(JSON.stringify(partial)));
   result=await tools.get(e.toolName).execute(e.toolCallId,e.input,{aborted:false},onUpdate,ctx);
  }else{
   for(const hook of hooks[e.type]){
    const value=await hook(e,ctx);
    if(!value)continue;
    if(value.block||value.action==="handled"){result=value;break}
    if(value.action==="transform"){e.text=value.text;result=value}
    if(value.content){e.content=value.content;result=value}
   }
  }
  return JSON.stringify({result,notes,updates});
 };
})()`

type runtime struct {
	providers []catalog.Registration
	ui        func(string, object) any
	log       *session.Log
	commands  []resources.Command
	events    []string
	vm        *goja.Runtime
	dispatch  goja.Callable
	cwd       string
}

func load(ctx context.Context, file string) (*runtime, []agent.Tool, error) {
	code := api.Build(api.BuildOptions{
		EntryPoints: []string{
			file,
		},
		Bundle:   true,
		Write:    false,
		Format:   api.FormatCommonJS,
		Target:   api.ES2020,
		Platform: api.PlatformNode,
		External: []string{"@earendil-works/*", "@mariozechner/*", "@sinclair/typebox", "typebox"},
		LogLevel: api.LogLevelSilent,
	})
	if len(code.OutputFiles) == 0 && len(code.Errors) == 0 {
		return nil, nil, errors.New("empty extension bundle")
	}
	if len(code.Errors) > 0 {
		return nil, nil, errors.New(code.Errors[0].Text)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	rt := &runtime{vm: goja.New(), cwd: cwd}
	rt.vm.SetMaxCallStackSize(2048)
	if err := rt.vm.Set("__piSession", rt.sessionCall); err != nil {
		return nil, nil, err
	}
	if err := rt.vm.Set("__piUI", rt.uiCall); err != nil {
		return nil, nil, err
	}
	stop := rt.interruptAfter(ctx, 5*time.Second)
	v, err := rt.vm.RunString(prelude + "\n" + string(code.OutputFiles[0].Contents) + "\n" + postlude)
	stop()
	if err != nil {
		return nil, nil, err
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return nil, nil, errors.New("invalid extension module")
	}
	rt.dispatch = fn
	var init struct {
		Providers []catalog.Registration
		Tools     []agent.Tool
		Commands  []resources.Command
		Events    []string
	}
	_, err = rt.call(ctx, object{"type": "init"}, &init)
	rt.commands, rt.events, rt.providers = init.Commands, init.Events, init.Providers
	for i := range rt.commands {
		rt.commands[i].Source = "extension"
		rt.commands[i].SourceInfo = resources.Source{Source: "cli", Scope: "temporary", Origin: "top-level", Path: file}
	}
	return rt, init.Tools, err
}

func (r *runtime) interruptAfter(ctx context.Context, budget time.Duration) func() {
	timed, cancel := context.WithTimeout(ctx, budget)
	done := make(chan struct{})
	stop := context.AfterFunc(timed, func() { r.vm.Interrupt(timed.Err()); close(done) })
	return func() {
		if !stop() {
			<-done
		}
		cancel()
		r.vm.ClearInterrupt()
	}
}

func (r *runtime) call(ctx context.Context, event object, dst any) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if event["cwd"] == nil {
		event["cwd"] = r.cwd
	}
	event["hasUI"] = agent.CurrentUI(ctx) != nil
	raw, err := json.Marshal(event)
	if err != nil {
		return nil, err
	}
	v, err := r.dispatchEvent(ctx, raw)
	if err != nil {
		return nil, err
	}
	promise, ok := v.Export().(*goja.Promise)
	if !ok || promise.State() == goja.PromiseStatePending {
		return nil, errors.New("extension did not settle synchronously")
	}
	if promise.State() == goja.PromiseStateRejected {
		return nil, fmt.Errorf("extension rejected: %s", promise.Result().String())
	}
	var reply struct {
		Result  json.RawMessage
		Updates []agent.ToolUpdate
		Notes   []string
	}
	if err := json.Unmarshal([]byte(promise.Result().String()), &reply); err != nil {
		return nil, err
	}
	// Dispatch after the JS call settles so an observer can enter the same VM.
	for _, update := range reply.Updates {
		agent.ReportToolUpdate(ctx, update)
	}
	if len(reply.Result) > 0 {
		err = json.Unmarshal(reply.Result, dst)
	}
	return reply.Notes, err
}
