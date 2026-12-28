import os.path as osp
from shop import Cart as Basket, tax

LIMIT = 10
low, high = 1, 2


class Order(Basket):
    """Order total docs."""

    rate = 3

    def __init__(self, price, *args, count: int = 1, **extra):
        self.price = price
        self.count = count

    @property
    def total(self):
        amount = self.price * tax(self.count)
        return amount

    async def send(self): ...


def build(price):
    global LIMIT
    order = Order(price, count=LIMIT)
    for index, value in enumerate([1]):
        order.price += index + value
    with open(osp.join("a")) as handle:
        handle.read()
    squares = [n * n for n in range(3)]

    def inner(x):
        return x + order.total

    try:
        inner(1)
    except ValueError as err:
        raise err
    return f"build {order.total}", lambda y: y


type Alias = int
