import {
	createSSRApp
} from "vue";
import App from "./App.vue";
import pinia from "./stores/index";

// 默认分享标题（各页面后续可自定义覆盖）
const SHARE_TITLE = "听力筛查";

// 拼接当前页面完整路径（含查询参数）作为转发落地页
function currentPagePath() {
	const pages = getCurrentPages();
	const cur = pages[pages.length - 1];
	if (!cur) return "/pages/home/home";
	const route = cur.route || (cur.$page && cur.$page.route) || "";
	// 登录页/异常场景分享首页，避免好友点开直接落到登录页
	if (!route || route.indexOf("pages/login/") === 0) return "/pages/home/home";
	const opts = cur.options || (cur.$page && cur.$page.options) || {};
	const qs = Object.keys(opts)
		.map((k) => `${k}=${encodeURIComponent(opts[k])}`)
		.join("&");
	return `/${route}${qs ? "?" + qs : ""}`;
}

export function createApp() {
	const app = createSSRApp(App);
	app.use(pinia);

	// 全局分享能力：所有页面支持「转发给朋友」与「分享到朋友圈」
	// （微信仅对声明了 onShareAppMessage/onShareTimeline 的页面开放右上角菜单）
	app.mixin({
		onShareAppMessage() {
			return {
				title: SHARE_TITLE,
				path: currentPagePath(),
			};
		},
		onShareTimeline() {
			// 朋友圈为单页模式打开，不带查询参数落地更稳
			return {
				title: SHARE_TITLE,
				query: "",
			};
		},
	});

	return {
		app,
	};
}
