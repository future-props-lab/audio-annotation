// @vitest-environment jsdom
import {act} from "react";
import {createRoot, type Root} from "react-dom/client";
import {QueryClient,QueryClientProvider} from "@tanstack/react-query";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {useAudioAnnotationEditorController} from "../src/features/audio-annotation/useAudioAnnotationEditorController";
const mock=vi.hoisted(()=>({save:vi.fn(),close:undefined as undefined|((signal:AbortSignal)=>Promise<unknown>)}));
vi.mock("@fpl/core-ui/lifecycle", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@fpl/core-ui/lifecycle")>()),
  useEditorSave: (save: typeof mock.close) => { mock.close = save; },
}));
vi.mock("@features/audio-annotation/segmentTranscription",()=>({useSegmentTranscription:()=>({})}));
const original={project_id:"fixture",revision:1,updated_at:"2026-12-10",segments:[],speakers:[]};
vi.mock("@features/audio-annotation/api",()=>({
 getAudioAnnotationProject:async()=>({id:"fixture",duration_ms:1000}),
 getAudioAnnotationDocument:async()=>({...original}),
 getAudioAnnotationWaveform:async()=>({peaks:[]}),
 putAudioAnnotationDocument:(...args:any[])=>mock.save(...args),putAudioAnnotationWaveform:vi.fn(),
}));
Object.assign(globalThis,{IS_REACT_ACT_ENVIRONMENT:true});
let root:Root,host:HTMLDivElement,client:QueryClient,value:any;
const guard=()=>{};
function Fixture(){value=useAudioAnnotationEditorController({projectId:"fixture",accountId:"owner",onBack:guard,registerNavigationGuard:guard});return null}
const settle=()=>new Promise(resolve=>setTimeout(resolve,30));
beforeEach(async()=>{
 vi.clearAllMocks();host=document.createElement("div");document.body.append(host);root=createRoot(host);
 client=new QueryClient({defaultOptions:{queries:{retry:false},mutations:{retry:false}}});
 await act(async()=>{root.render(<QueryClientProvider client={client}><Fixture/></QueryClientProvider>);await settle()});
 await act(async()=>{await settle()});expect(value.status).toBe("ready");
});
afterEach(()=>{act(()=>root.unmount());client.clear();host.remove()});
it("flushes debounced edits and waits for all edits made during an in-flight save",async()=>{
 let finish!:(value:any)=>void;
 mock.save.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve})).mockImplementation(async(_id,revision,data)=>({...original,...data,revision:revision+1}));
 act(()=>value.applySnapshot({segments:[],speakers:[{id:"a",name:"first"}]}));
 let closing!:Promise<unknown>;
 await act(async()=>{closing=mock.close!(new AbortController().signal);await Promise.resolve()});
 expect(mock.save).toHaveBeenCalledTimes(1);
 act(()=>value.applySnapshot({segments:[],speakers:[{id:"a",name:"latest"}]}));
 await act(async()=>{finish({...original,revision:2});await closing});
 expect(mock.save).toHaveBeenCalledTimes(2);expect(mock.save.mock.calls[1][1]).toBe(2);
 expect(mock.save.mock.calls[1][2].speakers[0].name).toBe("latest");expect(value.dirty).toBe(false);
 await act(async()=>{await mock.close!(new AbortController().signal)});expect(mock.save).toHaveBeenCalledTimes(2);
});
it("preserves the draft and rejects close when persistence fails",async()=>{
 mock.save.mockRejectedValue(new Error("save unavailable"));
 act(()=>value.applySnapshot({segments:[],speakers:[{id:"a",name:"draft"}]}));
 await act(async()=>{await expect(mock.close!(new AbortController().signal)).rejects.toThrow("save unavailable")});
 expect(value.dirty).toBe(true);expect(value.document.speakers[0].name).toBe("draft");
});
