import {memo,useMemo,useLayoutEffect, useRef, useState} from 'react'
import {Picture, useData, type Photo, type Pick as SelectPhoto} from './api'

import {wheelDistance,scrollVelocity,gridWindow,gridSize,zoomPosition,layout,anchor,count,months,periodTitle,type Section,type Period,type Mode} from './dates'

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
 query:string, total:number, pick:SelectPhoto, zoom:number,
 periods?:Period[], jump?:string, onJump?:()=>void
}
export function Grid({query,total,pick,zoom,periods,jump,onJump}:GridProps){
 const ref=useRef<HTMLDivElement>(null)
 const [size,resize]=useState({width:0,y:0,height:0,bar:0,origin:0})
 const [speed,setSpeed]=useState<number|null>(null)
 const heading=periods?64:0
 const {cols,rowHeight}=gridSize(size.width,zoom)
 const {sections,height}=useMemo(()=>layout(periods??[{period:null,n:total,cover:0}],cols,rowHeight,heading),[periods,total,cols,rowHeight,heading])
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
 const previous=useRef<{cols:number,height:number,sections:Section[]}|null>(null)
 useLayoutEffect(()=>{
  if(!size.width)return
  const el=ref.current!,main=el.closest('main')!
  const bar=main.querySelector('header')!.offsetHeight
  const start=main.getBoundingClientRect().top+bar-el.getBoundingClientRect().top
  const before=previous.current
  previous.current={cols,height:rowHeight,sections}
  if(jump){
   const dest=sections.find(s=>anchor(s.period)===jump)
   if(dest){main.scrollTop+=dest.top-start;onJump?.()}
  }else if(before&&(before.cols!==cols||before.height!==rowHeight)&&size.y+bar>0){
   // The browser may already have clamped scrollTop to the new grid height.
   main.scrollTop+=zoomPosition(before,sections,size.y+bar,cols,rowHeight)-start
  }
 },[size.width,cols,rowHeight,jump,periods])
 const {rows,low,high,renderLow,renderHigh,predictedTop,predictedBottom}=
  gridWindow(size.y,size.height,cols,rowHeight,speed??0)
 const per=cols*rows
 return <div ref={ref} className={'grid'+(rowHeight<90?' dense':'')+(withRail?' with-rail':'')} style={{height}}>
  {withRail&&railHeight>100&&height>railHeight+34&&<DateRail sections={sections} height={railHeight} start={size.y+size.bar} seek={seek}/>}
  {!!size.width&&sections.map(s=>{
   if(s.top+s.height<low||s.top>high)return null
   const first=Math.max(0,Math.floor((low-s.top-heading)/(rowHeight*rows)))
   const last=Math.min(Math.ceil(s.n/per),Math.ceil((high-s.top-heading)/(rowHeight*rows)))
   const blocks=[]
   const params=new URLSearchParams(query)
   params.set('grid','1')
   if(periods)params.set('period',anchor(s.period))
   for(let i=first;i<last;i++){
    params.set('offset',String(i*per))
    params.set('limit',String(Math.min(per,s.n-i*per)))
    const top=heading+i*rowHeight*rows
    const start=s.top+top,end=Math.min(s.top+s.height,start+rowHeight*rows)
    const inView=start<size.y+size.height&&end>size.y
    const predicted=start<predictedBottom&&end>predictedTop
    blocks.push(<Block key={i} upgrade={speed===null&&inView}
      renderTiles={start<renderHigh&&end>renderLow} priority={predicted?'high':inView?'auto':'low'}
      path={'photos?'+params} pick={pick} offset={s.offset+i*per}
      cols={cols} top={top} height={rowHeight}/>)
   }
   return <section className="photo-section" key={anchor(s.period)} style={{top:s.top,height:s.height}}>
    {periods&&<div className="month-heading"><h2>{periodTitle(s.period)}</h2><span>{count(s.n)}</span>
      {s.places?.length&&<span className="month-places" title={s.places.join(' · ')}>{s.places.join(' · ')}</span>}</div>}
    {blocks}
   </section>
  })}
 </div>
}

type PickGridPhoto=Pick<Photo,'path'|'id'|'description'|'alt'|'taken'|'camera'>&{tiny?:string}

const Block=memo(function Block({path,pick,offset,cols,top,height,upgrade,renderTiles,priority}:{
 upgrade:boolean,renderTiles:boolean,priority:RequestPriority,
 path:string,pick:SelectPhoto,offset:number,cols:number,top:number,height:number
}){
 // The query stays subscribed as it approaches the viewport. Removing a
 // distant block aborts its fetch through useData's AbortSignal.
 const photos=useData<PickGridPhoto[]>(path,true,priority)
 const [sharpPath,setSharpPath]=useState(upgrade?path:null)
 useLayoutEffect(()=>{
  if(upgrade)setSharpPath(path)
  else if(!renderTiles)setSharpPath(null)
 },[upgrade,renderTiles,path])
 if(!renderTiles)return null
 const sharp=sharpPath===path
 return <div className="block" style={{top,gridTemplateColumns:'repeat('+cols+',minmax(0,1fr))',gridAutoRows:height-2}}>
  {photos.error&&<p>{photos.error.message}</p>}
  {photos.data?.map((p,i)=>{
   const title=p.description||p.alt||p.path.split('/').pop()
   return <button className="frame" data-photo={p.id} key={p.path} onClick={()=>pick(p.id,i+offset)}
     title={p.path} aria-label={title}>
    {p.tiny&&<img className="mini" src={'data:image/jpeg;base64,'+p.tiny} alt="" decoding="async"/>}
    {(sharp||!p.tiny)&&<Picture key={p.tiny?"detail":"thumb"} id={p.id} lazy detail={!!p.tiny}/>}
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
