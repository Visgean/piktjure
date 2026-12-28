import {useLayoutEffect,type RefObject} from 'react'
import {recall,remember,capturePosition,restorePosition,type Position,type GridGeometry} from './navigation'

// Reuse the virtual grid's measured layout. No DOM measurements, layout
// recalculation or storage writes on the scroll event's hot path.
const grids=new WeakMap<HTMLElement,GridGeometry>()
export function useMeasuredGrid(ref:RefObject<HTMLElement|null>,geometry:GridGeometry|undefined){
 useLayoutEffect(()=>{
  if(!geometry)return
  const main=ref.current!.closest('main')!
  grids.set(main,geometry)
  return ()=>{grids.delete(main)}
 },[geometry])
}

export function usePosition(ref:RefObject<HTMLElement|null>,key:string,ready:boolean,jump?:string|number){
 useLayoutEffect(()=>{
  const main=ref.current!
  if(!jump)main.scrollTop=0
  if(!ready)return
  const saved=jump?undefined:recall(key)
  let pending:Position|undefined
  let timer:number|undefined
  function flush(){
   window.clearTimeout(timer)
   if(pending)remember(key,pending)
   pending=undefined
  }
  function scroll(){
   pending=capturePosition(main.scrollTop,grids.get(main))
   window.clearTimeout(timer)
   timer=window.setTimeout(flush,180)
  }
  // The grid needs its first width measurement before the browser can
  // scroll past the initial placeholder height.
  const frame=requestAnimationFrame(()=>{
   if(saved)main.scrollTop=restorePosition(saved,grids.get(main))
   if(jump)scroll()
   main.addEventListener('scroll',scroll,{passive:true})
   window.addEventListener('pagehide',flush)
  })
  return ()=>{
   cancelAnimationFrame(frame)
   main.removeEventListener('scroll',scroll)
   window.removeEventListener('pagehide',flush)
   flush()
  }
 },[key,ready])
}
