// Navbar: collapse menu on small screens, and dropdowns.
document.addEventListener('click', function (e) {
  var toggler = e.target.closest('.toggler');
  if (toggler) {
    var menu = document.getElementById(toggler.getAttribute('aria-controls'));
    var open = menu.classList.toggle('show');
    toggler.setAttribute('aria-expanded', open);
    return;
  }
  var dt = e.target.closest('.dropdown-toggle');
  document.querySelectorAll('.dropdown.show').forEach(function (d) {
    if (!dt || d !== dt.parentNode) {
      d.classList.remove('show');
      d.querySelector('.dropdown-toggle').setAttribute('aria-expanded', 'false');
    }
  });
  if (dt) {
    e.preventDefault();
    var open = dt.parentNode.classList.toggle('show');
    dt.setAttribute('aria-expanded', open);
  }
});
