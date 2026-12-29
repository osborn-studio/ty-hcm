/* 招聘演示副本，已适配虚构数据与本地运行。 */
import express from "express";
import path from "path";
import { createServer as createViteServer } from "vite";
const app = express();
const DEFAULT_PORT = 3000;
const MAX_PORT_ATTEMPTS = 20;
const HOST = "127.0.0.1";

function getPreferredPort() {
  const rawPort = process.env.PORT?.trim();
  if (!rawPort) return DEFAULT_PORT;

  const parsed = Number.parseInt(rawPort, 10);
  if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
    console.warn(`[startup] Invalid PORT=\"${rawPort}\". Falling back to ${DEFAULT_PORT}.`);
    return DEFAULT_PORT;
  }
  return parsed;
}

app.use(express.json({ limit: "10mb" }));

// Simulated fallback evaluation function
function runSimulatedEvaluation(prompt: string, candidates: any[]) {
  const p = prompt.toLowerCase();

  return candidates.map(cand => {
    let score = cand.matchScore || 75;
    const reasons: string[] = [];
    const risks: string[] = [];
    const questions: string[] = [];

    const candName = cand.name || "候选人";
    const candPosition = cand.position || "";
    const candSkills = Array.isArray(cand.skills) ? cand.skills.join(" ") : "";
    const candExp = cand.experience || "";
    const candSchool = cand.education || "";
    const candCompany = cand.lastCompany || "";

    let matchBonus = 0;

    if (p.includes("java") || p.includes("go") || p.includes("后端") || p.includes("高并发") || p.includes("微服务")) {
      const isBackend = candPosition.includes("后端") || candPosition.includes("Java") || candPosition.includes("Go") || candSkills.toLowerCase().includes("java") || candSkills.toLowerCase().includes("go");
      if (isBackend) {
        matchBonus += 15;
        reasons.push("技术栈（Java/Go/后端分布式）与当前在招岗位的硬性技术壁垒高度契合");
      }
    }

    if (p.includes("产品") || p.includes("pm") || p.includes("运营") || p.includes("增长")) {
      const isProduct = candPosition.includes("产品") || candPosition.includes("经理") || candPosition.includes("运营");
      if (isProduct) {
        matchBonus += 15;
        reasons.push("产品经理/运营相关的业务增长经验与目标岗位 JD 完全重叠");
      }
    }

    if (p.includes("大厂") || p.includes("架构") || p.includes("重构")) {
      const isBigCompany = ["示例企业12", "示例企业03", "示例企业06", "示例企业17", "示例企业15", "示例企业10"].some(c => candCompany.includes(c) || candExp.includes(c));
      if (isBigCompany) {
        matchBonus += 10;
        reasons.push("拥有头部大厂核心业务研发背景，具备优秀的规范和工程架构素养");
      }
    }

    if (p.includes("3年") || p.includes("三年") || p.includes("经验") || p.includes("资深")) {
      if ((cand.workYears || 3) >= 3) {
        matchBonus += 8;
        reasons.push(`具备 ${cand.workYears || 3} 年的丰富实战经历，符合中高级资深段位的稳定性考量`);
      }
    }

    score = Math.min(100, Math.max(45, score + matchBonus - 5));
    const hash = candName.charCodeAt(0) % 5;
    score = Math.min(100, Math.max(40, score + hash - 2));

    let conclusion: "强烈推荐" | "推荐面试" | "待人工确认" | "不推荐" = "待人工确认";
    if (score >= 88) {
      conclusion = "强烈推荐";
    } else if (score >= 75) {
      conclusion = "推荐面试";
    } else if (score >= 60) {
      conclusion = "待人工确认";
    } else {
      conclusion = "不推荐";
    }

    if (reasons.length === 0) {
      reasons.push(`候选人专业栈 ${candSkills.split(" ").slice(0, 3).join("/") || "基础技能"} 匹配情况符合预期。`);
      reasons.push("工作经历真实可靠，技术底盘契合目标开发岗位。");
    }

    risks.push("建议面试时细化考核该候选人在过去核心项目中的架构重构与调优深度。");
    questions.push(`请简述您在【${candCompany || "前司"}】期间主导或参与过的最具代表性的核心项目难点及解决方案。`);
    questions.push(`针对此次筛选重点中的“${prompt.slice(0, 15)}...”，谈谈您个人的实战技术理解。`);

    return {
      id: cand.id,
      score,
      conclusion,
      reasons,
      risks,
      questions
    };
  });
}

async function startServer() {
  // API routes FIRST
  app.get("/api/health", (req, res) => {
    res.json({ status: "ok" });
  });

  // AI scoring route
  app.post("/api/ai/score-resumes", async (req, res) => {
    const { prompt, candidates } = req.body;
    if (!prompt || !candidates || !Array.isArray(candidates)) {
      return res.status(400).json({ error: "Missing prompt or candidates array" });
    }

    // 仅使用原型内置的规则评分。
    const simulatedEvals = runSimulatedEvaluation(prompt, candidates);
    return res.json({ evaluations: simulatedEvals, isSimulated: true });
  });

  // Vite middleware for development
  if (!process.argv.includes('--preview')) {
    const vite = await createViteServer({
      server: { middlewareMode: true },
      appType: "spa",
    });
    app.use(vite.middlewares);
  } else {
    const distPath = path.join(process.cwd(), "dist");
    app.use(express.static(distPath));
    app.get("*", (req, res) => {
      res.sendFile(path.join(distPath, "index.html"));
    });
  }

  const preferredPort = getPreferredPort();
  await listenWithPortFallback(preferredPort);
}

async function listenWithPortFallback(startPort: number) {
  for (let offset = 0; offset < MAX_PORT_ATTEMPTS; offset += 1) {
    const port = startPort + offset;
    if (port > 65535) break;

    try {
      await new Promise<void>((resolve, reject) => {
        const server = app.listen(port, HOST);

        const onError = (error: NodeJS.ErrnoException) => {
          server.removeListener("listening", onListening);
          reject(error);
        };

        const onListening = () => {
          server.removeListener("error", onError);
          resolve();
        };

        server.once("error", onError);
        server.once("listening", onListening);
      });

      if (offset > 0) {
        console.warn(`[startup] Port ${startPort} is already in use. Switched to port ${port}.`);
      }
      console.log('[演示服务] http://127.0.0.1:' + port);
      return;
    } catch (error) {
      const err = error as NodeJS.ErrnoException;
      if (err.code === "EADDRINUSE") {
        if (offset === 0) {
          console.warn(`[startup] Port ${port} is already in use; trying the next available port...`);
        }
        continue;
      }
      throw error;
    }
  }

  throw new Error(
    `[startup] Could not find an available port from ${startPort} to ${Math.min(startPort + MAX_PORT_ATTEMPTS - 1, 65535)}.`,
  );
}

startServer().catch((error) => {
  console.error("[startup] Failed to start server:", error);
  process.exitCode = 1;
});
