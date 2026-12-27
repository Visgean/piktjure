import {memo,useMemo,useLayoutEffect, useRef, useState} from 'react'
import {duration} from './video'
import {usePinch} from './zoom'
import {selectFocused,useSelection} from './selection'
import {Picture, useData, type Photo, type Pick as SelectPhoto} from './api'

import {wheelDistance,scrollVelocity,gridWindow,gridPages,gridSize,zoomPosition,layout,anchor,count,months,periodTitle,type Section,type Period,type Mode} from './dates'

import {useMeasuredGrid} from './position'
import {DateRail} from './rail'

// Preserve native touch and keyboard movement. Blend coarse wheel steps over
// a few frames, dropping residual movement immediately on direction changes.
export function timelineWheel(main:HTMLElement,speed:number){
 let remaining=0,frame=0,last=0
 const reduced=matchMedia('(prefers-reduced-motion: reduce)')
 function stop(){
  cancelAnimationFrame(frame)
  frame=remaining=last=0
 }
 function run(now:number){
  const elapsed=last?Math.max(1,now-last):16
  last=now
  const step=Math.abs(remaining)<2?remaining:remaining*(1-Math.exp(-elapsed/36))
  remaining-=step
  main.scrollTop+=step
  if(remaining)frame=requestAnimationFrame(run)
  else stop()
 }
 function wheel(e:WheelEvent){
  const pixels=wheelDistance(e,speed,main.clientHeight)
  if(!pixels||!e.cancelable||e.defaultPrevented||(e.target as Element).closest('input,select,textarea')){stop();return}
  e.preventDefault()
  if(remaining*pixels<0)stop()
  if(reduced.matches||(e.deltaMode===0&&Math.abs(e.deltaY)<45&&!frame)){
   main.scrollTop+=pixels
   return
  }
  remaining+=pixels
  if(!frame)frame=requestAnimationFrame(run)
 }
 main.addEventListener('wheel',wheel,{passive:false})
 main.addEventListener('pointerdown',stop,true)
 main.addEventListener('keydown',stop,true)
 return ()=>{
  stop()
  main.removeEventListener('wheel',wheel)
  main.removeEventListener('pointerdown',stop,true)
  main.removeEventListener('keydown',stop,true)
 }
}

type GridProps = {
 query:string, total:number, pick:SelectPhoto, zoom:number,onZoom:(value:number)=>void,
 packed?:boolean, periods?:Period[], jump?:string, onJump?:()=>void
}
export function Grid({query,total,pick,zoom,onZoom,packed=false,periods,jump,onJump}:GridProps){
 const ref=useRef<HTMLDivElement>(null)
 const [size,resize]=useState({width:0,y:0,height:0,bar:0,origin:0})
 const [speed,setSpeed]=useState<number|null>(null)
 const heading=periods&&!packed?64:0
 const {cols,rowHeight}=gridSize(size.width,zoom)
 const {sections,height}=useMemo(()=>layout(periods??[{period:null,n:total,cover:0}],cols,rowHeight,heading,packed),[periods,total,cols,rowHeight,heading,packed])
 // Retain one photo throughout a pinch, including across column changes.
 const pinch=useRef<{period:string|null,index:number,part:number,y:number,value:number,until:number}|null>(null)
 usePinch(ref,(factor,x,y,start)=>{
  const rect=ref.current!.getBoundingClientRect()
  if(start||!pinch.current){
   const col=Math.max(0,Math.min(cols-1,Math.floor((x-rect.left)/rowHeight)))
   const index=Math.floor((y-rect.top)/rowHeight)*cols+col
   const section=sections.find(s=>packed?s.offset+s.n>index:s.top+s.height>y-rect.top)
   if(!section)return
   const row=Math.max(0,(y-rect.top-section.top-heading)/rowHeight)
   pinch.current={period:section.period,index:Math.max(0,Math.min(section.n-1,Math.floor(row)*cols+col-(section.firstCol??0))),part:row%1,y,value:zoom,until:0}
  }
  const pos=pinch.current
  pos.y=y
  pos.until=performance.now()+240
  pos.value=Math.min(330,Math.max(36,pos.value*factor))
  if(Math.round(pos.value)!==zoom)onZoom(Math.round(pos.value))
 })
 const geometry=useMemo(()=>periods&&size.width?{sections,cols,rowHeight,heading,origin:size.origin}:undefined,
  [periods,sections,cols,rowHeight,heading,size.origin,size.width])
 useMeasuredGrid(ref,geometry)
 const withRail=!!periods&&periods.length>1
 const railHeight=size.height-size.bar-34
 const seek=(s:Section)=>{
  const el=ref.current!,main=el.closest('main')!
  main.scrollTop+=s.top+el.getBoundingClientRect().top-main.getBoundingClientRect().top-size.bar
 }
 useLayoutEffect(()=>{
  const el=ref.current!,main=el.closest('main')!
  const header=main.querySelector('header')!
  const measure=()=>{
   const r=el.getBoundingClientRect(), container=main.getBoundingClientRect()
   const y=container.top-r.top,bar=header.offsetHeight
   resize({width:el.clientWidth,y,height:main.clientHeight,bar,origin:main.scrollTop-y-bar})
  }
  const observer=new ResizeObserver(measure)
  observer.observe(el)
  observer.observe(main)
  observer.observe(header)
  let idle:number,previousY=main.scrollTop,previousTime=0,velocity=0
  const scroll=()=>{
   const now=performance.now(),y=main.scrollTop
   const elapsed=previousTime?now-previousTime:16
   velocity=scrollVelocity(velocity,y-previousY,elapsed,main.clientHeight)
   previousY=y
   previousTime=now
   measure()
   setSpeed(velocity)
   clearTimeout(idle)
   idle=window.setTimeout(()=>{
    velocity=previousTime=0
    setSpeed(null)
   },145)
  }
  main.addEventListener('scroll',scroll,{passive:true})
  measure()
  return ()=>{clearTimeout(idle);observer.disconnect();main.removeEventListener('scroll',scroll)}
 },[])
 const previous=useRef<{cols:number,height:number,sections:Section[],heading:number,totalHeight:number}|null>(null)
 // Virtualize around the target position immediately, before the layout
 // effect adjusts scrollTop. This keeps the visible image nodes mounted.
 const before=previous.current
 let windowY=size.y
 const reflow=before&&size.y+size.bar>=0&&size.y+size.bar<before.totalHeight&&(before.cols!==cols||before.height!==rowHeight||before.heading!==heading)
 if(reflow&&before){
  const pos=pinch.current
  const section=pos&&pos.until>performance.now()?sections.find(s=>s.period===pos.period):undefined
  if(pos&&section){
   windowY=section.top+heading+(Math.floor((pos.index+(section.firstCol??0))/cols)+pos.part)*rowHeight-pos.y+(ref.current?.closest('main')?.getBoundingClientRect().top??0)
  }else{
   windowY=zoomPosition(before,sections,size.y+size.bar,cols,rowHeight)-size.bar
  }
  windowY=Math.max(0,Math.min(windowY,Math.max(0,height-size.height)))
 }
 useLayoutEffect(()=>{
  if(!size.width)return
  const el=ref.current!,main=el.closest('main')!
  const bar=main.querySelector('header')!.offsetHeight
  const start=main.getBoundingClientRect().top+bar-el.getBoundingClientRect().top
  previous.current={cols,height:rowHeight,sections,heading,totalHeight:height}
  if(jump){
   const dest=sections.find(s=>anchor(s.period)===jump)
   if(dest){main.scrollTop+=dest.top-start;onJump?.()}
  }else if(reflow){
   main.scrollTop+=windowY+bar-start
   const y=main.getBoundingClientRect().top-el.getBoundingClientRect().top
   resize(old=>({...old,y,bar}))
  }
 },[size.width,cols,rowHeight,jump,periods,heading])
 const {low,high,renderLow,renderHigh,predictedTop,predictedBottom}=
  gridWindow(windowY,size.height,cols,rowHeight,speed??0)
 return <div ref={ref} className={'grid'+(rowHeight<90?' dense':'')+(withRail?' with-rail':'')} style={{height}}>
  {withRail&&railHeight>100&&height>railHeight+34&&<DateRail sections={sections} height={railHeight} start={size.y+size.bar} seek={seek}/>}
  {!!size.width&&sections.map(s=>{
   if(s.top+s.height<low||s.top>high)return null
   const blocks=[]
   const params=new URLSearchParams(query)
   params.set('grid','1')
   if(periods)params.set('period',anchor(s.period))
   for(const page of gridPages(s,low,high,heading,cols,rowHeight)){
    params.set('offset',String(page.offset))
    params.set('limit',String(page.limit))
    const top=page.top,start=s.top+top,end=start+page.height
    const inView=start<windowY+size.height&&end>windowY
    const predicted=start<predictedBottom&&end>predictedTop
    blocks.push(<Block key={page.offset} column={page.column} upgrade={speed===null&&inView}
      renderTiles={start<renderHigh&&end>renderLow} priority={predicted?'high':inView?'auto':'low'}
      path={'photos?'+params} pick={pick} offset={s.offset+page.offset}
      cols={cols} top={top} height={rowHeight}/>)
   }
   return <section className="photo-section" key={anchor(s.period)} style={{top:s.top,height:s.height}}>
    {heading>0&&<div className="month-heading"><h2>{periodTitle(s.period)}</h2><span>{count(s.n)}</span>
      {s.places?.length&&<span className="month-places" title={s.places.join(' · ')}>{s.places.join(' · ')}</span>}</div>}
    {blocks}
   </section>
  })}
 </div>
}

type PickGridPhoto=Pick<Photo,'duration'|'path'|'id'|'description'|'alt'|'taken'|'camera'>&{tiny?:string;label?:string;stamp:string}

const Block=memo(function Block({path,pick,offset,column,cols,top,height,upgrade,renderTiles,priority}:{
 column:number,upgrade:boolean,renderTiles:boolean,priority:RequestPriority,
 path:string,pick:SelectPhoto,offset:number,cols:number,top:number,height:number
}){
 // The query stays subscribed as it approaches the viewport. Removing a
 // distant block aborts its fetch through useData's AbortSignal.
 const photos=useData<PickGridPhoto[]>(path,true,priority)
 const selection=useSelection()
 const block=useRef<HTMLDivElement>(null)
 const [large,setLarge]=useState<Set<string>>(()=>new Set())
 // Upgrade only settled, visible tiles that exceed the 480px thumbnail.
 // Keep the smaller decoded image in place until the new one can paint.
 const highDPI=height*window.devicePixelRatio>540
 useLayoutEffect(()=>{
  if(!renderTiles||!highDPI){setLarge(old=>old.size?new Set():old);return}
  if(!upgrade||!block.current)return
  const root=block.current.closest('main')
  const observer=new IntersectionObserver(entries=>{
   setLarge(old=>{
    const next=new Set(old)
    for(const entry of entries){
     const id=(entry.target as HTMLElement).dataset.photo!
     if(entry.isIntersecting)next.add(id)
     else next.delete(id)
    }
    return next
   })
  },{root})
  const timer=window.setTimeout(()=>block.current?.querySelectorAll('.frame').forEach(el=>observer.observe(el)),180)
  return ()=>{clearTimeout(timer);observer.disconnect()}
 },[renderTiles,upgrade,highDPI,path,cols,top,height,photos.data])
 const [sharpPath,setSharpPath]=useState(upgrade?path:null)
 useLayoutEffect(()=>{
  if(upgrade)setSharpPath(path)
  else if(!renderTiles)setSharpPath(null)
 },[upgrade,renderTiles,path])
 if(!renderTiles)return null
 const sharp=sharpPath===path
 return <div ref={block} className="block" style={{top,gridTemplateColumns:'repeat('+cols+',minmax(0,1fr))',gridAutoRows:height-2}}>
  {photos.error&&<p>{photos.error.message}</p>}
  {photos.data?.map((p,i)=>{
   const title=p.description||p.alt||p.path.split('/').pop()
   const file={asset:p.id,path:p.path,stamp:p.stamp}
   return <button style={i===0?{gridColumnStart:column+1}:undefined} aria-pressed={selection.has(file)} onKeyDown={e=>selectFocused(e,file,selection)} className="frame" data-mark={p.label} data-photo={p.id} key={p.path} onClick={e=>e.ctrlKey||e.metaKey?selection.toggle(file):pick(p.id,i+offset)}
     title={p.path} aria-label={title}>
    {p.tiny&&<img className="mini" src={'data:image/jpeg;base64,'+p.tiny} alt="" decoding="async"/>}
    {(sharp||!p.tiny)&&<Picture key={p.tiny?"detail":"thumb"} id={p.id} lazy detail={!!p.tiny}/>}
    {large.has(String(p.id))&&<Picture key="large" id={p.id} detail large viewport="edge=960" prefetch/>}
    {p.duration!=null&&<span className="movie-badge">▶ {duration(p.duration)}</span>}
    <span className="caption">{p.description||p.taken?.slice(0,10)||'Undated'}<small>{p.camera}</small></span>
   </button>
  })}
 </div>
})

export function Overview({mode,periods,open}:{mode:Mode,periods:Period[],open:(period:string)=>void}){
 const years=new Map<string,Period[]>()
 for(const p of periods){
  const year=p.period?.slice(0,4)||'Undated'
  if(!years.has(year))years.set(year,[])
  years.get(year)!.push(p)
 }
 const card=(p:Period,text:string,n:number)=><button className="moment" key={text} onClick={()=>open(anchor(p.period))}>
  <Picture id={p.cover} lazy/>
  <span><strong>{text}</strong><small>{count(n)}</small></span>
 </button>
 if(mode==='Years')return <div className="moments years">{Array.from(years,([year,list])=>card(list[0],year,list.reduce((n,p)=>n+p.n,0)))}</div>
 return <>{Array.from(years,([year,list])=><section key={year}>
  <h2>{year}</h2><div className="moments">{list.map(p=>card(p,p.period?months[Number(p.period.slice(5))-1]:year,p.n))}</div>
 </section>)}</>
}
