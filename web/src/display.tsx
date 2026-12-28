import {useLayoutEffect,useRef,useState} from 'react'
import {api} from './api'
import {modes,type Mode,minZoom,maxZoom} from './dates'

const themes=['Light','Dark','System'] as const
export type Display={
 scrollSpeed:number,hideScreenshots:boolean, theme:typeof themes[number], mode:Mode, zoom:number, direction:'oldest'|'newest'
}
type Change=(patch:Partial<Display>)=>void

export function useDisplay(initial:Display){
 const [display,set]=useState(initial)
 const [error,warn]=useState(false)
 const current=useRef(initial)
 const pending=useRef<Display|null>(null)
 const saving=useRef(false)
 useLayoutEffect(()=>{
  const media=matchMedia('(prefers-color-scheme: dark)')
  const apply=()=>document.documentElement.dataset.theme=display.theme==='System'?(media.matches?'Dark':'Light'):display.theme
  apply()
  media.addEventListener('change',apply)
  return ()=>media.removeEventListener('change',apply)
 },[display.theme])
 // Coalesce slider changes during a write and keep responses in order.
 const delay=useRef<number|undefined>(undefined)
 const frame=useRef(0)
 useLayoutEffect(()=>()=>cancelAnimationFrame(frame.current),[])
 function change(patch:Partial<Display>){
  current.current={...current.current,...patch}
  if(patch.zoom!==undefined){
   if(!frame.current)frame.current=requestAnimationFrame(()=>{frame.current=0;set(current.current)})
  }else set(current.current)
  pending.current=current.current
  window.clearTimeout(delay.current)
  if(patch.zoom!==undefined)delay.current=window.setTimeout(save,180)
  else void save()
 }
 async function save(){
  if(saving.current)return
  saving.current=true
  while(pending.current){
   const next=pending.current
   pending.current=null
   try {await api('display',next); warn(false)}
   catch {warn(true)}
  }
  saving.current=false
 }
 return {display,change,error}
}

export function Zoom({zoom,change}:{zoom:number,change:Change}){
 const step=(delta:number)=>change({zoom:Math.min(maxZoom,Math.max(minZoom,zoom+delta))})
 return <div className="zoom-control">
  <button aria-label="Smaller thumbnails" disabled={zoom<=minZoom} onClick={()=>step(zoom<=48?-4:-24)}>−</button>
  <input aria-label="Thumbnail size" type="range" min={minZoom} max={maxZoom} value={zoom} onChange={e=>change({zoom:Number(e.target.value)})}/>
  <button aria-label="Larger thumbnails" disabled={zoom>=maxZoom} onClick={()=>step(zoom<48?4:24)}>+</button>
 </div>
}

export function DisplaySettings({display,change}:{display:Display,change:Change}){
 return <section className="preferences">
  <h2>Appearance</h2>
  <div className="line"><strong>Theme</strong>
   <div className="segments" role="group" aria-label="Theme">
    {themes.map(theme=><button key={theme} aria-pressed={display.theme===theme} onClick={()=>change({theme})}>{theme}</button>)}
   </div>
  </div>
  <h2>Timeline</h2>
  <label className="line screenshot-setting">
   <div><strong>Hide screenshots in Photos</strong><small>They’re still available in Screenshots, Public and Folders.</small></div>
   <input type="checkbox" role="switch" checked={display.hideScreenshots} onChange={e=>change({hideScreenshots:e.target.checked})}/>
  </label>
  <label className="line"><strong>Direction</strong>
   <select value={display.direction} onChange={e=>change({direction:e.target.value as Display['direction']})}>
    <option value="oldest">Oldest first</option><option value="newest">Newest first</option>
   </select>
  </label>
  <div className="line"><strong>View</strong>
   <div className="segments" role="group" aria-label="Timeline view">
    {modes.map(mode=><button key={mode} aria-pressed={display.mode===mode} onClick={()=>change({mode})}>{mode}</button>)}
   </div>
  </div>
  <label className="line"><strong>Scroll speed</strong>
   <select value={display.scrollSpeed} onChange={e=>change({scrollSpeed:Number(e.target.value)})}>
    {[1,1.5,2,2.5,3,4,5].map(speed=><option key={speed} value={speed}>{speed}×{speed===1?' (native)':''}</option>)}
   </select>
  </label>
  <div className="line"><strong>Thumbnail size</strong><Zoom zoom={display.zoom} change={change}/></div>
  <p>All timeline views use this order. Undated photos stay at the end. Folders keep their album order.</p>
 </section>
}
