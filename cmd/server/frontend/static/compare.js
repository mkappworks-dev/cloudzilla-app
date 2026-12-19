// Sends the compare page's pickers to the comparison they describe. Changing the head repository drops the head
// branch, since the branch list belongs to the repository; the page then opens that repository's default branch.
// Changing the base before any head is chosen keeps the picker empty rather than comparing the default branch.
function compareGo(form, owner, repo, changed) {
  var e = function (s) {
    return encodeURIComponent(s).replace(/%2F/g, "/");
  };
  var headBranch = changed === "head_repo" ? "" : form.elements.head_branch.value;
  if (!headBranch && changed !== "head_repo") {
    location.assign("/" + e(owner) + "/" + e(repo) + "/compare/" + e(form.elements.base_branch.value));
    return;
  }
  location.assign(
    "/" + e(owner) + "/" + e(repo) + "/compare/" + e(form.elements.base_branch.value) + "..." +
      e(form.elements.head_repo.value) + ":" + e(headBranch),
  );
}
