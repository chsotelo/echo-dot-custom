package watch

import (
	"encoding/json"
	"fmt"
	"strings"
)

// player is the JavaScript that drives one site's own player.
type player struct {
	pause, play, info string
	skip              func(secs int) string
	volume            func(a Action) string
}

// Info is what a player says about itself.
type Info struct {
	Title  string  `json:"title"`
	About  string  `json:"about"`
	Paused bool    `json:"paused"`
	At     float64 `json:"at"`   // seconds
	Left   float64 `json:"left"` // minutes
	Next   int64   `json:"next"` // the next episode, if there is one
}

// Netflix is always driven through its own player: calling play() on the video leaves the
// poster frozen on the screen.
const (
	nfPlayer = `(()=>{const v=netflix.appContext.state.playerApp.getAPI().videoPlayer,i=v.getAllPlayerSessionIds();if(!i.length)throw new Error("no player");return v.getVideoPlayerBySessionId(i[i.length-1])})()`
	ytVideo  = `document.querySelector("#movie_player video,video.html5-main-video,video")`
)

func level(a Action, now string) string {
	if a.Rel {
		return fmt.Sprintf("%s+(%d)", now, a.N)
	}
	return fmt.Sprint(a.N)
}

var players = map[string]player{
	Netflix: {
		pause: nfPlayer + `.pause()`,
		play:  `(()=>{const b=[...document.querySelectorAll('button')].find(e=>/Continuar reproduciendo|Continue (Playing|Watching)/i.test(e.innerText));b?b.click():` + nfPlayer + `.play()})()`,
		skip: func(s int) string {
			return fmt.Sprintf(`(()=>{const p=%s;p.seek(Math.max(0,Math.min(p.getDuration()-5000,p.getCurrentTime()+(%d))))})()`, nfPlayer, s*1000)
		},
		volume: func(a Action) string {
			return fmt.Sprintf(`(()=>{const p=%s;const v=Math.max(0,Math.min(100,%s));p.setVolume(v/100);return v})()`, nfPlayer, level(a, "Math.round(p.getVolume()*100)"))
		},
		info: `(()=>{const p=` + nfPlayer + `,id=p.getMovieId(),v=netflix.appContext.state.playerApp.getState().videoPlayer.videoMetadata[id]._metadataObject.video;let e='',next=0,found=false;for(const s of v.seasons||[])for(const x of s.episodes||[]){const i=x.id||x.episodeId;if(found&&!next)next=i;if(i===id){e=', temporada '+s.seq+', capítulo '+x.seq;found=true}}return{title:v.title+e,about:v.synopsis||'',paused:p.isPaused(),at:p.getCurrentTime()/1000,left:(p.getDuration()-p.getCurrentTime())/60000,next}})()`,
	},
	YouTube: {
		pause: ytVideo + `.pause()`,
		play:  `void ` + ytVideo + `.play().catch(()=>{})`, // its promise waits for buffering
		skip: func(s int) string {
			return fmt.Sprintf(`(()=>{const v=%s;v.currentTime=Math.max(0,Math.min(v.duration-2,v.currentTime+(%d)))})()`, ytVideo, s)
		},
		volume: func(a Action) string {
			return fmt.Sprintf(`(()=>{const m=document.querySelector('#movie_player');const v=Math.max(0,Math.min(100,%s));m.unMute();m.setVolume(v);return v})()`, level(a, "Math.round(m.getVolume())"))
		},
		info: `(()=>{const v=` + ytVideo + `,m=document.querySelector('#movie_player'),n=x=>Number.isFinite(x)?x:0;return{title:(m.getVideoData&&m.getVideoData().title)||document.title.replace(/ - YouTube$/,''),paused:v.paused,at:n(v.currentTime),left:n((v.duration-v.currentTime)/60)}})()`,
	},
}

const (
	ytUnmute     = `(()=>{const m=document.querySelector('#movie_player');if(m.isMuted&&m.isMuted())m.unMute()})()`
	ytFullscreen = `(()=>{const w=document.querySelector('ytd-watch-flexy');if(!w)return false;if(!document.fullscreenElement)document.querySelector('.ytp-fullscreen-button')?.click();return true})()`
	// The second where it is stuck loading, or -1.
	ytStuck = `(()=>{const v=` + ytVideo + `;return v.readyState<3?Math.floor(v.currentTime):-1})()`
)

// What stands between us and Netflix.
const (
	gateNone    = 0
	gateClicked = 1 // the profile was asked for and chosen
	gateUnknown = 2 // the profile was asked for and ours is not there
	gateLogin   = 3
)

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

const gateRe = `/Qui[eé]n est[aá] viendo|Who.s watching/i`

// nfGate chooses the profile when Netflix asks who is watching, which it does on every load.
func nfGate(profile string) string {
	return `(()=>{if(/\/login/.test(location.pathname))return 3;if(!` + gateRe + `.test(document.body.innerText))return 0;const e=[...document.querySelectorAll('button,a')].find(e=>e.innerText.trim()===` + quote(profile) + `);if(!e)return 2;e.click();return 1})()`
}

// nfType searches from the page's own box: about a second, against five for loading the page.
func nfType(q string) string {
	return `(()=>{const i=document.querySelector('input[name=search]');if(!i||` + gateRe + `.test(document.body.innerText))return false;Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(i,` + quote(q) + `);i.dispatchEvent(new Event('input',{bubbles:true}));return true})()`
}

// nfResults reads the titles once the page shows this search, not the one before.
func nfResults(q string) string {
	return `new URLSearchParams(location.search).get('q')===` + quote(q) + `?[...new Map([...document.querySelectorAll('a[href*=jbv]')].map(a=>[(a.getAttribute('href').match(/jbv=(\d+)/)||[])[1],(a.getAttribute('aria-label')||a.innerText||'').trim()])).entries()].filter(e=>e[0]&&e[1]):[]`
}

func siteOf(url string) string {
	switch {
	case strings.HasPrefix(url, "https://www.netflix.com/watch/"):
		return Netflix
	case strings.HasPrefix(url, "https://www.youtube.com/watch"):
		return YouTube
	}
	return ""
}

func siteName(site string) string {
	if site == YouTube {
		return "YouTube"
	}
	return "Netflix"
}
