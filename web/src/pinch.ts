export type Pinch=(factor:number,x:number,y:number,start:boolean)=>void

// Browser trackpads send Ctrl+wheel or WebKit gesture events. Touch screens
// provide two independent contacts. Handle just one stream per gesture.
export function listenPinch(el:HTMLElement,change:Pinch){
 let distance=0,gesture=0,lastWheel=-Infinity,suppressUntil=0
 function emit(factor:number,x:number,y:number,start:boolean){
  if(!(factor>0&&Number.isFinite(factor)))return
  change(factor,x,y,start)
 }
 function wheel(e:WheelEvent){
  if(!e.ctrlKey||e.defaultPrevented||!e.cancelable)return
  e.preventDefault()
  if(distance||gesture||!e.deltaY)return
  const delta=e.deltaY*(e.deltaMode===1?16:e.deltaMode===2?el.clientHeight:1)
  emit(Math.exp(Math.min(.65,Math.max(-.65,-delta*.01))),e.clientX,e.clientY,e.timeStamp-lastWheel>200)
  lastWheel=e.timeStamp
 }
 function touch(e:TouchEvent){
  if(e.touches.length!==2){
   if(distance)suppressUntil=performance.now()+350
   distance=0
   return
  }
  if(e.cancelable)e.preventDefault()
  const [a,b]=[e.touches[0],e.touches[1]]
  const next=Math.hypot(a.clientX-b.clientX,a.clientY-b.clientY)
  if(next>0)emit(distance?next/distance:1,(a.clientX+b.clientX)/2,(a.clientY+b.clientY)/2,!distance)
  distance=next
 }
 function webkit(event:Event){
  const e=event as Event&{scale:number;clientX:number;clientY:number}
  if(e.cancelable)e.preventDefault()
  if(e.type==='gestureend'){gesture=0;return}
  if(distance||!(e.scale>0))return
  const rect=el.getBoundingClientRect()
  emit(gesture?e.scale/gesture:1,e.clientX??rect.left+rect.width/2,e.clientY??rect.top+rect.height/2,!gesture)
  gesture=e.scale
 }
 function click(e:MouseEvent){
  if(e.detail&&performance.now()<suppressUntil){e.preventDefault();e.stopPropagation()}
 }
 const controller=new AbortController()
 const options={passive:false,signal:controller.signal}
 el.addEventListener('wheel',wheel,options)
 for(const name of ['touchstart','touchmove','touchend','touchcancel'] as const)el.addEventListener(name,touch,options)
 for(const name of ['gesturestart','gesturechange','gestureend'])el.addEventListener(name,webkit,options)
 el.addEventListener('click',click,{capture:true,signal:controller.signal})
 return ()=>controller.abort()
}

// The image is centered within any axis that still fits the viewport.
// Account for disappearing letterboxing as the zoom crosses that boundary.
export function zoomAxis(viewport:number,fitted:number,scroll:number,point:number,scale:number,target:number){
 const before=Math.max(viewport,fitted*scale)
 const after=Math.max(viewport,fitted*target)
 const offset=(scroll+point-before/2)*target/scale+after/2-point
 return {size:after,scroll:Math.max(0,Math.min(after-viewport,offset))}
}

// Listen on the viewport, not individual images, so prefetch and image
// replacement don't interrupt a swipe. Leave the video control strip alone.
export function listenSwipe(el:HTMLElement,move:(direction:number)=>void){
 let start:{x:number;y:number;id:number}|undefined
 let blockClickUntil=0
 function begin(e:TouchEvent){
  start=undefined
  if(e.touches.length!==1||el.classList.contains('zoom'))return
  const t=e.touches[0]
  if((e.target as Element)?.closest?.('video')&&t.clientY>el.getBoundingClientRect().bottom-64)return
  start={x:t.clientX,y:t.clientY,id:t.identifier}
 }
 function cancel(){start=undefined}
 function end(e:TouchEvent){
  const first=start
  start=undefined
  const t=e.changedTouches[0]
  if(!first||!t||e.touches.length||first.id!==t.identifier||el.classList.contains('zoom'))return
  const dx=t.clientX-first.x,dy=t.clientY-first.y
  if(Math.abs(dx)<Math.max(38,Math.min(80,el.clientWidth*.13))||Math.abs(dx)<Math.abs(dy)*1.5)return
  if(e.cancelable)e.preventDefault()
  blockClickUntil=performance.now()+350
  move(dx<0?1:-1)
 }
 function click(e:MouseEvent){
  if(e.detail&&performance.now()<blockClickUntil){e.preventDefault();e.stopPropagation()}
 }
 const controller=new AbortController()
 const signal=controller.signal
 el.addEventListener('touchstart',begin,{passive:true,signal})
 el.addEventListener('touchcancel',cancel,{signal})
 el.addEventListener('touchend',end,{passive:false,signal})
 el.addEventListener('click',click,{capture:true,signal})
 return ()=>controller.abort()
}
