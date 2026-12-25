// The full screen, exit full screen and pop out icons, for every page of the web interface and the
// guest pages. Change them here only (Android: res/drawable/ic_full_screen, ic_exit_full_screen,
// ic_pop_out). ATI holds the shapes on the usual 24-unit grid; atIcon(name, size) gives a whole
// <svg> in the text colour, and a skin's icon of the same name takes its place.
const ATI=(()=>{const p=d=>`<path fill="currentColor" stroke="none" transform="scale(.0234375)" d="${d}"/>`;
 return{full:p("M129 129H398V213H274L453 393L393 453L213 274V398H129ZM895 129H626V213H750L571 393L631 453L811 274V398H895ZM129 895H398V811H274L453 631L393 571L213 750V626H129ZM895 895H626V811H750L571 631L631 571L811 750V626H895Z"),
  exitfull:p("M85 145L145 85L363 303V171H448V448H171V363H303ZM939 145L879 85L661 303V171H576V448H853V363H721ZM85 879L145 939L363 721V853H448V576H171V661H303ZM939 879L879 939L661 721V853H576V576H853V661H721Z"),
  popout:p("M128 192H576V256H192V832H768V448H832V896H128ZM640 107H917V384H853V215L498 570L454 525L808 171H640Z")}})();
function atIcon(k,s){s=s||20;const sk=window.SKIN_ICONS&&SKIN_ICONS[k];
 return sk?sk.replace("<svg",`<svg width="${s}" height="${s}" aria-hidden="true"`):`<svg width="${s}" height="${s}" viewBox="0 0 24 24" aria-hidden="true">${ATI[k]}</svg>`}
