// limits: array=1000
const t = (name, f) => { try { console.log(name, String(f())) } catch (e) { console.log(name, e.name, e.message) } };
const far = [1, 2]; far[5000] = 1; far[3000] = 7;
t("lastIndexOf far", () => far.lastIndexOf(1));
t("lastIndexOf far from", () => far.lastIndexOf(7, 4000));
t("lastIndexOf far near", () => far.lastIndexOf(2, 4000));
t("lastIndexOf far miss", () => far.lastIndexOf(9));
t("indexOf far", () => far.indexOf(7));
t("indexOf far miss", () => far.indexOf(9, 1));
t("includes far", () => far.includes(7));
t("includes far from", () => far.includes(7, 4000));
t("includes far undef", () => far.includes(undefined));
t("includes far undef3", () => far.includes(undefined, 5000));
t("includes far miss", () => far.includes(9, 2));
t("includes from", () => [1, 2].includes(1, 5));
