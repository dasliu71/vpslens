// Canvas uses only presentation strings derived from the redacted report.
// It does not capture the DOM, browse, upload, or fetch external fonts.
export type HealthShareSection = { label:string; lines:string[] }
export function paintHealthShare(canvas:HTMLCanvasElement,title:string,subtitle:string,sections:HealthShareSection[],dark:boolean) {
  const width=720,pad=34,inner=width-pad*2,lineHeight=31
  const ctx=canvas.getContext('2d')
  if(!ctx) throw Error('Canvas unavailable')
  const family='"Noto Sans CJK SC", system-ui, sans-serif'
  const font=(size:number,weight=400)=>weight+' '+size+'px '+family
  function lines(text:string,size:number,weight:number){
    ctx!.font=font(size,weight)
    const rows:string[]=[]
    let row=''
    for(const unit of Array.from(text)){
      if(row && ctx!.measureText(row+unit).width>inner){rows.push(row);row=unit}
      else row+=unit
    }
    if(row)rows.push(row)
    return rows
  }
  const blocks=sections.filter(s=>s.lines.length).map(section=>({
    label:lines(section.label,25,650),
    rows:section.lines.flatMap(s=>lines(s,20,400)),
  }))
  const head=lines(title,40,740),sub=lines(subtitle,20,400)
  const h=pad*2 + head.length*53 + sub.length*lineHeight + blocks.reduce((sum,b)=>sum+24+(b.label.length+b.rows.length)*lineHeight,0)
  if(h>9000) throw Error('Report image too large')
  canvas.width=width
  canvas.height=h
  const palette=dark?{bg:'#122034',text:'#edf4ff',muted:'#bed2ed',accent:'#80c4f7'}:{bg:'#f4f8ff',text:'#132848',muted:'#3c5f83',accent:'#0a5a93'}
  ctx.fillStyle=palette.bg
  ctx.fillRect(0,0,width,h)
  ctx.textBaseline='top'
  let y=pad
  function write(rows:string[],size:number,weight:number,color:string,spacing:number){
    ctx!.font=font(size,weight)
    ctx!.fillStyle=color
    for(const row of rows){ctx!.fillText(row,pad,y);y+=spacing}
  }
  write(head,40,740,palette.text,53)
  write(sub,20,400,palette.muted,lineHeight)
  for(const block of blocks){
    y+=24
    write(block.label,25,650,palette.accent,lineHeight)
    write(block.rows,20,400,palette.text,lineHeight)
  }
}
