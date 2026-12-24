// Mounted only by the standalone home. The host owns the conversation and
// the editor. The extension is a flex child, not a fixed overlay under it.
export const homeCSS = `
[data-content-phase=hero] [data-conversation-scroll]:has([data-ee-home]){
  justify-content:flex-start!important; padding-block:clamp(12px,4vh,52px) 16px; overflow-y:auto;
}
[data-content-phase=hero] [data-composer-seat] :has(> [data-slot="conversation.input.dock"] [data-ee-home]) > :first-child {
  order:-2;
}
[data-ee-profile]{order:-1; align-self:center; text-align:center; padding:1px 16px; font-size:13px; line-height:1.5; color:inherit; opacity:.77; overflow-wrap:anywhere}
[data-ee-home],[data-ee-links]{
  --ee-ink:currentColor; --ee-line:color-mix(in srgb,currentColor 13%,transparent);
  --ee-dim:color-mix(in srgb,currentColor 66%,transparent);
  --ee-soft:color-mix(in srgb,currentColor 3%,transparent);
  --ee-blue:light-dark(#3453c2,#a9bfff);
  --ee-tint:color-mix(in srgb,var(--ee-blue) 8%,transparent);
  line-height:1.55;font-size:13px;color:inherit;text-align:left;
}
[data-ee-home]{order:1;margin:0 var(--dsh-composer-side-clearance,16px);min-width:0;container:eehome / inline-size;}
[data-ee-home] *,[data-ee-links] *{box-sizing:border-box}
:is([data-ee-home],[data-ee-links]) button{
  font:inherit;color:inherit;line-height:1.5;cursor:pointer;padding:4px 10px;border:1px solid var(--ee-line);border-radius:8px;
  background:transparent;display:inline-flex;align-items:center;justify-content:center;gap:5px;transition:background-color .14s;
}
:is([data-ee-home],[data-ee-links]) button:not(:disabled):hover{background:var(--ee-tint);color:var(--ee-blue);border-color:color-mix(in srgb,var(--ee-blue) 38%,transparent)}
:is([data-ee-home],[data-ee-links]) button:disabled{opacity:.55;cursor:default}
:is([data-ee-home],[data-ee-links]) :is(button,select,summary,a):focus-visible{outline:2px solid var(--ee-blue);outline-offset:2px}
:is([data-ee-home],[data-ee-links]) button.ee-go{background:#405fd8;color:white;border-color:transparent}
:is([data-ee-home],[data-ee-links]) button.ee-go:not(:disabled):hover{background:#2d4bbc;color:white}
:is([data-ee-home],[data-ee-links]) button.ee-text{color:var(--ee-blue);border-color:transparent;padding:3px 5px}
[data-ee-home] .ee-flex{display:flex;align-items:center;gap:7px;flex-wrap:wrap;min-width:0}
[data-ee-home] .ee-between{justify-content:space-between}
[data-ee-home] .ee-muted,[data-ee-links] .ee-muted{color:var(--ee-dim);font-size:12px}
[data-ee-home] .ee-guess{margin-top:4px;display:flex;align-items:center;gap:7px;min-width:0}
[data-ee-home] .ee-guess .ee-muted{white-space:nowrap}
[data-ee-home] button.ee-chip{border-radius:20px;min-width:0;font-size:12px;padding:4px 10px;max-width:100%;background:var(--ee-soft)}
[data-ee-home] .ee-guess .ee-chip{max-width:31%}
[data-ee-home] .ee-guess .ee-go{margin-left:auto;flex:none;white-space:nowrap;font-weight:550;padding:5px 12px}
[data-ee-home] .ee-cut{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;display:block;min-width:0}
[data-ee-home] .ee-dept{border:1px solid var(--ee-line);background:var(--ee-soft);border-radius:12px;padding:8px 10px;margin-top:12px;gap:6px}
[data-ee-home] .ee-dept [aria-pressed=true]{background:#405fd8;color:white;border-color:transparent}
[data-ee-home] .ee-dept .ee-add{border-style:dashed}
[data-ee-home] .ee-dept .ee-preview-note{margin-left:auto;font-size:12px}
[data-ee-home] .ee-dept .ee-portal{white-space:nowrap}
@container eehome (max-width:750px){[data-ee-home] .ee-dept button.ee-chip{padding-inline:7px}}
[data-ee-home] .ee-dept-links{margin:5px 0 0;padding:8px 12px 10px;border:1px solid var(--ee-line);border-radius:11px;overflow-wrap:anywhere}
[data-ee-home] .ee-dept-links a{color:var(--ee-blue);border-radius:5px;padding:3px 5px;text-decoration:none}
[data-ee-home] .ee-dept-links a:hover{text-decoration:underline;background:var(--ee-tint)}
[data-ee-home] .ee-dept-links .ee-muted{font-size:12px;margin-top:4px}
[data-ee-home] .ee-dept .ee-members{max-width:min(200px,100%);font:inherit;background:var(--ee-soft);color:inherit;border:1px solid var(--ee-line);border-radius:8px;padding:4px 6px}
[data-ee-home] .ee-dept .ee-members[data-active]{color:var(--ee-blue);border-color:currentColor;background:var(--ee-tint)}
[data-ee-home] .ee-preview-info{margin:6px 2px}
[data-ee-home] .ee-dept select{max-width:100%}
[data-ee-home] .ee-dept{overflow-wrap:anywhere}
[data-ee-home] .ee-dept button.ee-chip[aria-pressed=true]:hover{color:white;background:#304cb9}
[data-ee-home] .ee-heading{margin:15px 0 8px}
[data-ee-home] .ee-heading strong{font-size:14px;font-weight:600}
[data-ee-home] .ee-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px}
[data-ee-home] .ee-card{display:flex;align-items:flex-start;gap:12px;border:1px solid var(--ee-line);border-radius:13px;padding:12px 14px;min-width:0;overflow:hidden}
[data-ee-home] .ee-card:hover{border-color:color-mix(in srgb,var(--ee-blue) 39%,transparent)}
[data-ee-home] .ee-card-main{flex:1;min-width:0}
[data-ee-home] .ee-card-name{display:flex;align-items:baseline;gap:6px;font-weight:600;font-size:14px;line-height:21px}
[data-ee-home] .ee-card-name .ee-muted{max-width:46%;font-weight:400;font-size:11px;flex:0 6 auto}
[data-ee-home] .ee-card-desc{font-size:12px;color:var(--ee-dim);margin:2px 0 7px;line-height:18px;height:18px}
[data-ee-home] .ee-card-action{display:flex;align-items:center;justify-content:space-between;gap:6px}
[data-ee-home] .ee-card-action button{font-size:12px;padding:3px 10px;border-radius:7px;flex:none}
[data-ee-home] .ee-tag{font-size:11.5px;line-height:20px;padding:0 7px;border-radius:5px;color:var(--ee-blue);background:var(--ee-tint)}
[data-ee-home] .ee-caution{color:light-dark(#965007,#ffcf92);background:color-mix(in srgb,#d89933 12%,transparent)}
[data-ee-home] .ee-panel{margin-top:12px;border:1px solid color-mix(in srgb,var(--ee-blue) 26%,transparent);padding:12px 14px;border-radius:12px;background:var(--ee-tint);overflow-wrap:anywhere}
[data-ee-home] .ee-panel .ee-flex+.ee-flex,[data-ee-home] .ee-panel p{margin:7px 0 0}
[data-ee-home] .ee-diagnosis{display:grid;gap:8px;grid-template-columns:1fr 1fr;margin:10px 0}
[data-ee-home] .ee-diagnosis label{font-size:12px;min-width:0;display:flex;flex-direction:column;gap:3px}
[data-ee-home] select{font:inherit;color:inherit;min-width:0;max-width:100%;border:1px solid var(--ee-line);border-radius:6px;background:transparent;padding:4px 6px}
[data-ee-home] select option{color:CanvasText;background:Canvas}
[data-ee-home] .ee-report{font-size:12px;margin:8px 0 0;color:var(--ee-dim)}
[data-ee-shortcuts]{
  --ee-blue:light-dark(#3655c3,#a9bfff);--ee-hover:color-mix(in srgb,currentColor 6%,transparent);
  --ee-line:color-mix(in srgb,currentColor 12%,transparent);
  min-width:0;width:100%;padding:5px 0 4px;margin-top:4px;border-block:1px solid var(--ee-line);
  box-sizing:border-box;font-size:13px;line-height:1.4;
}
[data-ee-shortcuts] .ee-clip{min-width:0;white-space:nowrap;text-overflow:ellipsis;overflow:hidden}
[data-ee-shortcuts] :is(.ee-app-head,.ee-app-row,.ee-app-open,.ee-app-head button,.ee-inbox-toggle){
  display:flex;align-items:center;min-width:0
}
[data-ee-shortcuts] :is(.ee-app-head button,.ee-app-open,.ee-inbox-toggle,.ee-available){
  color:inherit;font:inherit;text-align:start;cursor:pointer;border:0;border-radius:7px;background:transparent;
}
[data-ee-shortcuts] .ee-app-head{justify-content:space-between;gap:4px;font-size:12px;font-weight:600}
[data-ee-shortcuts] .ee-app-head button{gap:6px;padding:5px 7px;color:color-mix(in srgb,currentColor 68%,transparent)}
[data-ee-shortcuts] .ee-app-head .ee-gallery-open{color:var(--ee-blue);flex:none}
[data-ee-shortcuts] .ee-fold{
  display:block;flex:none;box-sizing:border-box;width:6px;height:6px;
  border-right:1.4px solid currentColor;border-bottom:1.4px solid currentColor;transform:rotate(-45deg)
}
[data-ee-shortcuts] :is(.ee-app-head [aria-expanded=true],.ee-inbox-toggle[aria-expanded=false]) .ee-fold{
  transform:translateY(-1px) rotate(45deg)
}
[data-ee-shortcuts] .ee-inbox-toggle[aria-expanded=true] .ee-fold{transform:translateY(1px) rotate(225deg)}
[data-ee-shortcuts] :is(.ee-app-head button,.ee-app-row,.ee-available,.ee-inbox-toggle):hover{background:var(--ee-hover)}
[data-ee-shortcuts] :is(.ee-app-head,.ee-app-row) button:focus-visible{outline:2px solid var(--ee-blue);outline-offset:-2px}
[data-ee-shortcuts] .ee-app-list{display:grid;grid-template-columns:minmax(0,1fr);gap:1px}
[data-ee-shortcuts] .ee-app-row{border-radius:8px;gap:2px;padding-right:1px}
[data-ee-shortcuts] .ee-app-open{flex:1;gap:8px;padding:5px 2px 5px 8px}
[data-ee-shortcuts] .ee-dot{flex:0 0 6px;height:6px;border-radius:50%}
[data-ee-shortcuts] .ee-app-row>div>button[aria-haspopup=menu]{opacity:.55;border-radius:6px;min-height:26px}
[data-ee-shortcuts] .ee-app-row>div>button[aria-haspopup=menu]:is(:hover,:focus-visible,[aria-expanded=true]){
  background:var(--ee-hover)!important;opacity:1}
[data-ee-shortcuts] .ee-available{padding:5px 8px;color:var(--ee-blue);font-size:12px}
[data-ee-shortcuts] .ee-inbox-toggle{justify-content:center;min-width:25px;padding:3px;min-height:25px}
[data-ee-shortcuts] .ee-app-list>[role=status]{font-size:12px;padding:4px 8px;overflow-wrap:anywhere;max-height:52px;overflow:auto}
/* On narrow screens the host turns the sidebar into a drawer. Its transform
   also makes it the containing block for the shared fixed gallery. */
[data-ee-shortcuts] [data-dsh-ee-ui=apps-gallery]{container:eesidegallery / inline-size}
@container eesidegallery (max-width:490px){
  [data-ee-shortcuts] [data-dsh-ee-ui=apps-gallery]>[role=dialog]{min-width:0;width:100%!important}
  [data-ee-shortcuts] [data-dsh-ee-ui=apps-gallery]>[role=dialog]>div:first-child{
    display:grid!important;grid-template-columns:minmax(0,1fr) auto;gap:8px!important;padding:12px 12px 5px!important
  }
  [data-ee-shortcuts] .dshee-gsearch{grid-area:2 / 1 / 3 / -1;min-width:0;max-width:none!important;width:100%}
  [data-ee-shortcuts] [data-dsh-ee-ui=gallery-tabs]{padding-inline:7px!important;overflow-x:auto;flex:none;gap:1px!important}
  [data-ee-shortcuts] [data-dsh-ee-tab]{white-space:nowrap;padding-inline:6px!important}
  [data-ee-shortcuts] [data-dsh-ee-ui=apps-gallery]>[role=dialog]>div:last-of-type{padding:12px!important;gap:12px!important}
  [data-ee-shortcuts] [data-dsh-ee-ui=apps-gallery]>[role=dialog]>label{padding:10px!important}
}
[data-ee-links]{padding:0 5px;position:relative;min-width:0}
[data-ee-links] .ee-link{width:100%;justify-content:space-between;gap:4px;text-align:left;padding:6px 8px;margin-bottom:5px;font-size:12.5px}
[data-ee-portal]{display:flex;align-items:center;min-width:0;margin:4px 0 2px;border-radius:8px;
  border:1px dashed color-mix(in srgb,var(--ee-blue) 35%,transparent);background:color-mix(in srgb,var(--ee-blue) 4%,transparent);
  color:var(--ee-blue);font-size:12px;font-weight:600;line-height:1.45}
[data-ee-portal] a{display:flex;align-items:center;gap:5px;min-width:0;min-height:31px;padding:4px 7px;
  text-decoration:none;color:inherit;border-radius:7px}
[data-ee-portal] a:first-of-type{max-width:53%;flex-shrink:0}
[data-ee-portal] a:last-of-type{flex:1}
[data-ee-portal] a:hover{background:var(--ee-tint);text-decoration:underline;text-underline-offset:3px}
[data-ee-portal] a:focus-visible{outline-offset:-2px}
[data-ee-portal] .ee-portal-icon,[data-ee-portal] .ee-portal-arrow{font:15px/1 "Segoe UI Symbol",sans-serif;flex:none}
[data-ee-portal] .ee-portal-arrow{margin-inline-start:auto}
[data-ee-portal] .ee-portal-sep{font-size:14px;opacity:.7;flex:none}
[data-ee-portal=compact]{background:none;border:0;padding:0;margin:2px auto;flex-direction:column;gap:4px;
  color:inherit;align-self:center;width:36px}
[data-ee-portal=compact] a:is(:first-of-type,:last-of-type){
  justify-content:center;width:36px;max-width:100%;height:36px;flex:none;padding:0}
[data-ee-portal=compact] a:hover{color:var(--ee-blue)}
[data-ee-shortcuts] .ee-unread{box-sizing:border-box;background:#c63746;color:white;font-weight:600;font-size:11px;min-width:18px;line-height:18px;border-radius:16px;padding:0 5px;text-align:center}
[data-ee-links] .ee-inbox{max-height:min(180px,20vh);overflow:auto;padding:0 3px}
[data-ee-links] .ee-lead{font-size:12px;white-space:normal;overflow-wrap:anywhere;border-bottom:1px solid var(--ee-line);padding:6px 0}
[data-ee-links] .ee-lead button{font-size:11px;padding:2px 6px;margin-top:4px}
/* DSH adds its own retry action alongside the launcher while disconnected.
   Give the action a separate row so both its label and the identity fit. */
[data-slot="sidebar.settings"] > :has([data-collapsed=false]>[data-ee-account]):has(>button[data-phase]){
  display:grid;grid-template-columns:minmax(0,1fr);row-gap:4px
}
[data-slot="sidebar.settings"] > :has([data-collapsed=false]>[data-ee-account])>button[data-phase]{
  grid-row:1;justify-self:stretch;justify-content:center
}
[data-ee-launcher]{flex:1;min-width:0;position:relative}
[data-ee-launcher]>button{
  display:flex;align-items:center;justify-content:center;height:48px;padding:5px 7px;border:0;background:transparent;
  border-radius:var(--dsw-radius-md,10px);cursor:pointer;color:var(--dsw-alias-label-primary,inherit);font:inherit;width:100%;box-sizing:border-box
}
[data-ee-launcher]>button[data-collapsed=true]{height:36px;width:36px;padding:0}
[data-ee-launcher]>button:is(:hover,[aria-expanded=true]),[data-ee-menu]>button:is(:hover,:focus-visible),
[data-ee-account-dialog] button:not([data-ee-confirm]):hover{background:var(--dsw-alias-interactive-bg-hover,color-mix(in srgb,currentColor 7%,transparent))}
[data-ee-launcher] button:focus-visible{outline:2px solid var(--dsw-alias-brand-normal,#4777f4);outline-offset:-2px}
[data-ee-menu],[data-ee-account-dialog]{
  color:var(--dsw-alias-label-primary,CanvasText);background:var(--dsw-alias-bg-elevated,light-dark(#fff,#242631));
  box-sizing:border-box;border:1px solid color-mix(in srgb,currentColor 10%,transparent);
  box-shadow:0 6px 28px #101c371a,0 2px 5px #0c162309;font:inherit;
  max-width:calc(100vw - 16px);max-height:calc(100dvh - 16px);overflow:auto;overscroll-behavior:contain
}
[data-ee-menu]{position:fixed;margin:0;inset:auto;width:232px;padding:5px;border-radius:14px;z-index:1000}
[data-ee-menu]>button{
  width:100%;display:flex;align-items:center;gap:10px;text-align:start;padding:9px 11px;min-height:39px;
  border-radius:9px;font-size:14px;line-height:1.45;background:transparent;color:inherit;border:none;cursor:pointer
}
[data-ee-menu] svg{flex:none}
[data-ee-menu] kbd{font:inherit;font-size:11px;margin-inline-start:auto;white-space:nowrap;opacity:.56}
[data-ee-menu]>button[data-action=logout]{color:light-dark(#be3441,#ffa2ab);position:relative;margin-top:9px}
[data-ee-menu]>button[data-action=logout]:before{
  content:"";position:absolute;inset-inline:8px;top:-5px;height:1px;background:color-mix(in srgb,CanvasText 11%,transparent)
}
[data-ee-account-dialog]{margin:auto;width:386px;padding:22px;border-radius:18px;font-size:14px;line-height:1.6;text-align:start;overflow-wrap:anywhere}
[data-ee-account-dialog]::backdrop{background:#0c142c40}
[data-ee-account-dialog] h2{font-size:17px;font-weight:650;line-height:1.5;margin:0 0 12px;color:inherit}
[data-ee-account-dialog] p{margin:0;color:color-mix(in srgb,currentColor 78%,transparent)}
[data-ee-account-dialog] dl{margin:0}
[data-ee-account-dialog] dl>div{display:flex;justify-content:space-between;gap:12px;padding-block:7px}
[data-ee-account-dialog] dl>div+div{border-top:1px solid color-mix(in srgb,currentColor 8%,transparent)}
[data-ee-account-dialog] dt{opacity:.64;flex:none}
[data-ee-account-dialog] dd{margin:0;text-align:end}
[data-ee-account-dialog] footer{margin-top:20px;display:flex;flex-wrap:wrap;gap:9px;justify-content:flex-end}
[data-ee-account-dialog] button{border-radius:9px;cursor:pointer;padding:7px 16px;background:transparent;
  color:inherit;border:1px solid color-mix(in srgb,currentColor 18%,transparent);font:inherit;font-weight:500}
[data-ee-account-dialog] [data-ee-confirm]{border-color:transparent;background:#c33943;color:#fff}
[data-ee-account-dialog] [data-ee-confirm]:hover{background:#ab2b34}
[data-ee-account-dialog] button:disabled{opacity:.60;cursor:wait}
[data-ee-account]{
  display:flex;align-items:center;min-width:0;width:100%;gap:10px;color:inherit;position:relative;text-align:start;
}
[data-ee-account] .ee-avatar{display:grid;place-items:center;flex:0 0 30px;height:30px;border-radius:50%;font-size:15px;
  font-weight:650;line-height:1;color:white;background:linear-gradient(137deg,#64a7ff,#465ceb 83%);box-shadow:inset 0 0 0 1px #00000009}
[data-ee-account] .ee-identity{min-width:0;flex:1;display:grid;gap:1px;line-height:1.35}
[data-ee-account] :is(.ee-name,.ee-role){overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
[data-ee-account] .ee-name{font-size:13px;font-weight:650}
[data-ee-account] .ee-role{font-size:11px;color:color-mix(in srgb,currentColor 67%,transparent)}
[data-ee-account] .ee-connected{width:8px;height:8px;flex:none;border-radius:50%;background:#8b93a1;margin-inline-end:4px}
[data-ee-account] :is(.ee-avatar,.ee-connected),[data-ee-shortcuts] :is(.ee-unread,.ee-dot){corner-shape:round}
[data-ee-account=online] .ee-connected{background:#10b981}
[data-ee-account=unavailable] .ee-connected{background:#d97706}
[data-ee-account=signed-out] .ee-avatar{background:color-mix(in srgb,currentColor 10%,transparent);color:inherit}
[data-collapsed=true]>[data-ee-account]{width:30px}
[data-collapsed=true]>[data-ee-account] .ee-identity{display:none}
[data-collapsed=true]>[data-ee-account] .ee-connected{position:absolute;right:0;bottom:0;margin:0;box-shadow:0 0 0 2px var(--dsw-specific-sidebar-fill,Canvas)}
@media (max-height:600px){
  [data-ee-shortcuts] .ee-app-open{padding-block:2px}
  [data-ee-shortcuts] .ee-app-list{max-height:17vh;overflow-y:auto}
  [data-ee-links] .ee-inbox{max-height:14vh}
}
@media (max-height:450px){
  [data-ee-shortcuts]{max-height:24vh;overflow-y:auto}
}
@container eehome (max-width:630px){
  [data-ee-home] .ee-grid,[data-ee-home] .ee-diagnosis{grid-template-columns:1fr}
  [data-ee-home] .ee-guess{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:6px}
  [data-ee-home] .ee-guess .ee-muted{grid-column:1;grid-row:1}
  [data-ee-home] .ee-guess .ee-go{grid-column:2;grid-row:1}
  [data-ee-home] .ee-guess .ee-chip{max-width:100%;justify-content:flex-start}
  [data-ee-home] .ee-guess .ee-chip:nth-last-child(2):nth-child(even){grid-column:1/-1}
  [data-ee-home] .ee-heading .ee-muted{display:none}
}
@media (prefers-reduced-motion: reduce){:is([data-ee-home],[data-ee-links]) button{transition:none}}
`;
