import {useEffect,useLayoutEffect,useRef,useState,type RefObject} from 'react'
import {api} from './api'

export const movieName=(path:string)=>/\.(mp4|mov|webm|m4v|mkv|avi|mts|m2ts|3gp)$/i.test(path)
export function duration(seconds:number){
 if(!seconds)return 'Video'
 const n=Math.max(1,Math.round(seconds))
 return Math.floor(n/60)+':'+String(n%60).padStart(2,'0')
}
export function useViewport(ref:RefObject<HTMLElement|null>,id:number,ids:Set<number>){
 const [box,setBox]=useState({width:0,height:0})
 const nearby=useRef<number[]>([])
 nearby.current=Array.from(ids).filter(i=>i!==id&&i>0)
 useLayoutEffect(()=>{
  const el=ref.current
  if(!el)return
  const pixels=(n:number)=>Math.min(8192,Math.max(64,Math.round(n*window.devicePixelRatio/64)*64))
  const resize=()=>{
   const width=pixels(el.clientWidth),height=pixels(el.clientHeight)
   if(el.clientWidth&&el.clientHeight)setBox(old=>old.width===width&&old.height===height?old:{width,height})
  }
  resize()
  const observer=new ResizeObserver(resize)
  observer.observe(el)
  window.addEventListener('resize',resize)
  return ()=>{observer.disconnect();window.removeEventListener('resize',resize)}
 },[ref])
 useEffect(()=>{
  if(!box.width||id<0)return
  const timer=setTimeout(()=>{
   if(!document.hidden)void api('viewport',{id,...box,nearby:nearby.current}).catch(()=>{})
  },750)
  return ()=>clearTimeout(timer)
 },[box,id])
 return box.width?'vw='+box.width+'&vh='+box.height:''
}

export function Movie({url,poster,onReady}:{url:string;poster:string;onReady?:()=>void}){
 // Keep the stream stable across layout changes, including fullscreen.
 const [initial]=useState(url)
 const [state,set]=useState<'resolve'|'original'|'waiting'|'compatible'|'failed'>(initial.includes('/review/')?'original':'resolve')
 const [stream,setStream]=useState(initial)
 const compatible=initial+(initial.includes('?')?'&':'?')+'compatible=1'
 useEffect(()=>{
  if(state!=='waiting'&&state!=='resolve')return
  const controller=new AbortController()
  let timer:number
  async function check(){
   try{
    const response=await fetch(state==='waiting'?compatible:initial,{method:'HEAD',signal:controller.signal})
    if(response.status===202)timer=window.setTimeout(check,2000)
    else if(response.ok){
     const choice=response.headers.get('X-Piktjure-Stream')
     setStream(choice?initial+'&stream='+choice:compatible)
     set(state==='resolve'?'original':'compatible')
    }else set('failed')
   }catch{if(!controller.signal.aborted)set('failed')}
  }
  void check()
  return ()=>{controller.abort();clearTimeout(timer)}
 },[state,compatible,initial])
 return <div className="movie" onClick={e=>e.stopPropagation()}>
 {state==='resolve'?<img src={poster} alt=""/>:state==='waiting'||state==='failed'?<><img src={poster} alt=""/><p role="status">{state==='waiting'?'Preparing a compatible video…':'Could not play this video.'}</p></>:
 <video key={state} autoPlay muted controls playsInline poster={poster} src={stream}
  onLoadedMetadata={onReady} onError={()=>set(state==='original'?'waiting':'failed')}/>}
 </div>
}
