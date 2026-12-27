import {useLayoutEffect,useRef,useState,type RefObject} from 'react'
import {listenSwipe,listenPinch,zoomAxis,type Pinch} from './pinch'

export function usePinch(ref:RefObject<HTMLElement|null>,change:Pinch,key?:string|number){
 const latest=useRef(change)
 useLayoutEffect(()=>{latest.current=change})
 useLayoutEffect(()=>{
  if(!ref.current)return
  return listenPinch(ref.current,(...args)=>latest.current(...args))
 },[ref,key])
}

export function usePhotoZoom(key:string|number){
 const ref=useRef<HTMLDivElement>(null)
 const [scale,setScale]=useState(1)
 // Keep the decoded original through repeated pinches on the same photo.
 const [fullKey,setFullKey]=useState<string|number>()
 const next=useRef(1)
 const origin=useRef({left:0,top:0})
 const size=useRef({width:'100%',height:'100%'})
 function image(){
  return ref.current?.querySelector<HTMLImageElement|HTMLCanvasElement>('.photo-surface:not([hidden]) > img[data-ready], img.review-full, .photo-surface:not([hidden]) canvas')
 }
 useLayoutEffect(()=>{
  next.current=1
  size.current={width:"100%",height:"100%"}
  origin.current={left:0,top:0}
  setScale(1)
  setFullKey(undefined)
 },[key])
 function zoomTo(value:number,x?:number,y?:number){
  const el=ref.current
  if(!el)return
  const target=Math.min(12,Math.max(1,value))
  const rect=el.getBoundingClientRect()
  const img=image()
  const w=el.clientWidth,h=el.clientHeight
  if(!w||!h)return
  const iw=img instanceof HTMLCanvasElement?img.width:img?.naturalWidth
  const ih=img instanceof HTMLCanvasElement?img.height:img?.naturalHeight
  const fit=iw&&ih?Math.min(w/iw,h/ih):1
  const horizontal=zoomAxis(w,(iw||w)*fit,el.scrollLeft,x===undefined?w/2:x-rect.left,scale,target)
  const vertical=zoomAxis(h,(ih||h)*fit,el.scrollTop,y===undefined?h/2:y-rect.top,scale,target)
  size.current={width:horizontal.size/w*100+'%',height:vertical.size/h*100+'%'}
  origin.current={left:horizontal.scroll,top:vertical.scroll}
  next.current=target
  if(target>1)setFullKey(key)
  setScale(target)
 }
 usePinch(ref,(factor,x,y)=>zoomTo(next.current*factor,x,y),key)
 useLayoutEffect(()=>{
  const el=ref.current
  if(el){
   el.scrollLeft=origin.current.left
   el.scrollTop=origin.current.top
  }
 },[scale])
 return {ref,scale,full:fullKey===key,size:scale===1?undefined:size.current}

}

export function useSwipe(ref:RefObject<HTMLElement|null>,move:(delta:number)=>void,open=true){
 const latest=useRef(move)
 useLayoutEffect(()=>{latest.current=move})
 useLayoutEffect(()=>{
  if(!open||!ref.current)return
  return listenSwipe(ref.current,d=>latest.current(d))
 },[ref,open])
}
