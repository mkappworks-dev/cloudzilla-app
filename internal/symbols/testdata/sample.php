<?php
namespace Shop\Orders;

use Shop\Base as Root;
use function Shop\tax;

const LIMIT = 10;
define('OTHER', 2);

interface Priced { public function total(int $rate): int; }

trait Logs { protected $log = []; }

enum Color: string { case Red = 'r'; const Fallback = 1; }

class Order extends Root implements Priced
{
    use Logs;
    const RATE = 2;
    private int $price, $count = 1;
    public static $shared;

    public function __construct(private string $name, int $price) {
        $this->price = $price;
    }

    public function total(int $rate): int
    {
        $sum = $this->price * $rate + self::RATE + LIMIT;
        foreach ([1] as $key => $value) { $sum += $value; }
        $fn = fn($x) => $x + $sum;
        $other = function ($y) use ($sum) { return $y; };
        try { tax($sum); } catch (\Exception $err) { throw $err; }
        return Order::$shared;
    }
}

function build(int $price): Order { return new Order("build $price", $price); }
