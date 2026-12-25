/* made by sdk/words/copy.mjs: do not edit */
export type Form = string | readonly string[];
export const WORDS: Readonly<Record<'risks' | 'warnings' | 'errors' | 'ends', Readonly<Record<string, { en: Form; ru: Form }>>>> = {
 "risks": {
  "honeypot": {
   "en": "The check of this token says that it cannot be sold once it is bought. The money would most likely be gone.",
   "ru": "Проверка токена показала, что после покупки его не продать. Деньги, скорее всего, пропадут."
  },
  "honeypot:sell": {
   "en": "The check of this token says that it cannot be sold. The sale would most likely not go through, and the network's cost and the fee would be gone.",
   "ru": "Проверка токена показала, что продать его нельзя. Продажа, скорее всего, не пройдёт, а расходы сети и комиссия пропадут."
  },
  "minimum_not_kept": {
   "en": "This token's wallet drops the condition «not less than». If the price runs away during the swap, the swap is not cancelled and less may come than shown.",
   "ru": "Кошелёк этого токена отбрасывает условие «не меньше». Если цена уйдёт во время обмена, он не отменится, и придёт меньше, чем показано."
  },
  "imitates": {
   "en": [
    "This is not {original}, only a token with a name like it.",
    "This token's name imitates a well-known one."
   ],
   "ru": [
    "Это не {original}, а другой токен с похожим именем.",
    "Имя этого токена подделано под известный."
   ]
  },
  "unchecked": {
   "en": "This token has not been checked yet: it may take a tax or refuse to be sold.",
   "ru": "Этот токен ещё не проверен: он может брать налог или не дать себя продать."
  }
 },
 "warnings": {
  "price_changed": {
   "en": [
    "The price has changed: {now} instead of {was}.",
    "The price has changed a little."
   ],
   "ru": [
    "Цена изменилась: {now} вместо {was}.",
    "Цена немного изменилась."
   ]
  },
  "impact_changed": {
   "en": [
    "This swap now moves the price by {impact} instead of {impact_was}.",
    "This swap now moves the price further than it did."
   ],
   "ru": [
    "Теперь обмен сдвинет цену на {impact} вместо {impact_was}.",
    "Теперь обмен сдвинет цену сильнее, чем раньше."
   ]
  },
  "amount_clamped": {
   "en": [
    "Only {in} is spent, the rest stays in the wallet.",
    "Less is spent than was asked for, the rest stays in the wallet."
   ],
   "ru": [
    "Уйдёт только {in}, остальное останется в кошельке.",
    "Уйдёт меньше, чем указано, остальное останется в кошельке."
   ]
  },
  "amount_clamped:end": {
   "en": [
    "These are the last tokens of the launch: only {in} is spent, the rest stays in the wallet.",
    "These are the last tokens of the launch: less is spent than was asked for."
   ],
   "ru": [
    "Это последние токены сбора: уйдёт только {in}, остальное останется в кошельке.",
    "Это последние токены сбора: уйдёт меньше, чем указано."
   ]
  },
  "amount_clamped:limit": {
   "en": [
    "One purchase may take {in} at the most here. The rest stays in the wallet.",
    "One purchase may not take so much here: less is spent."
   ],
   "ru": [
    "За одну покупку здесь можно потратить не больше {in}. Остальное останется в кошельке.",
    "За одну покупку здесь столько потратить нельзя: уйдёт меньше."
   ]
  },
  "amount_clamped:wallet": {
   "en": [
    "One wallet may buy {most} at the most here, so only {in} is spent. The rest stays in the wallet.",
    "One wallet may buy only so much here: less is spent than was asked for."
   ],
   "ru": [
    "Одному кошельку здесь можно купить не больше {most}, поэтому уйдёт только {in}. Остальное останется в кошельке.",
    "Один кошелёк может купить здесь только часть: уйдёт меньше, чем указано."
   ]
  },
  "may_stop_at_hub": {
   "en": [
    "The route goes through {hub}. If the price runs away on the second step, at least {stop} comes instead of {to}.",
    "The route goes through another token and may end there if the price runs away."
   ],
   "ru": [
    "Путь идёт через {hub}. Если цена уйдёт на втором шаге, вместо {to} придёт не меньше {stop}.",
    "Путь идёт через другой токен и может закончиться на нём, если цена уйдёт."
   ]
  },
  "taxed": {
   "en": [
    "This token takes a tax: {buy} of a purchase and {sell} of a sale. It is in the numbers already.",
    "This token takes a tax. It is in the numbers already."
   ],
   "ru": [
    "Токен берёт налог: {buy} с покупки и {sell} с продажи. В расчёте он уже есть.",
    "Токен берёт налог. В расчёте он уже есть."
   ]
  },
  "high_slippage": {
   "en": [
    "The price may move by {slippage} before the swap is cancelled. That is a lot.",
    "The price may move a lot before the swap is cancelled."
   ],
   "ru": [
    "Обмен отменится, только если цена уйдёт больше чем на {slippage}. Это много.",
    "До отмены обмена цена может уйти далеко."
   ]
  },
  "high_price_impact": {
   "en": [
    "This swap itself moves the price by {impact}. A smaller amount gets a better rate.",
    "This swap itself moves the price a lot. A smaller amount gets a better rate."
   ],
   "ru": [
    "Сам обмен сдвинет цену на {impact}. На меньшую сумму курс будет лучше.",
    "Сам обмен заметно сдвинет цену. На меньшую сумму курс будет лучше."
   ]
  },
  "impact_unknown": {
   "en": "How far this swap moves the price is not known.",
   "ru": "Насколько обмен сдвинет цену, неизвестно."
  },
  "launchpad": {
   "en": "This token is still on its launchpad: its rate is known, but it cannot be swapped here yet.",
   "ru": "Токен ещё на лаунчпаде: его курс виден, но обменять его здесь пока нельзя."
  },
  "wallet_locked": {
   "en": "These tokens were bought on Blum and are still locked in the wallet. They have to be unlocked once before the first sale.",
   "ru": "Эти токены куплены на Blum и ещё заперты в кошельке. Перед первой продажей их нужно один раз разблокировать."
  },
  "slippage_tightened": {
   "en": "The price moved a little since it was shown. No less comes than was promised.",
   "ru": "Цена немного сдвинулась с тех пор, как её показали. Придёт не меньше обещанного."
  },
  "route_changed": {
   "en": "A better route was found since the price was shown. No less comes than was promised.",
   "ru": "Нашёлся путь лучше показанного. Придёт не меньше обещанного."
  },
  "balance_unverified": {
   "en": "The wallet's balance could not be read. If it holds too little, the wallet will not send the swap.",
   "ru": "Баланс кошелька прочитать не удалось. Если на нём не хватает, кошелёк обмен не отправит."
  }
 },
 "errors": {
  "?": {
   "en": "It did not work.",
   "ru": "Не получилось."
  },
  "after": {
   "en": "The swap may have gone out. Look in the wallet before trying again.",
   "ru": "Обмен мог уйти. Прежде чем пробовать ещё раз, нужно посмотреть в кошелёк."
  },
  "invalid_request": {
   "en": "Something in the request is not right. Check the amount and the address.",
   "ru": "В запросе что-то не так. Стоит проверить сумму и адрес."
  },
  "unknown_token": {
   "en": [
    "There is no token {text}. Close ones: {close}.",
    "There is no token {text}.",
    "There is no such token."
   ],
   "ru": [
    "Токена {text} нет. Похожие: {close}.",
    "Токена {text} нет.",
    "Такого токена нет."
   ]
  },
  "not_found": {
   "en": "There is no such token.",
   "ru": "Такого токена нет."
  },
  "no_market": {
   "en": "Nobody trades this token against GRAM.",
   "ru": "Этот токен не торгуется за GRAM."
  },
  "no_market:emptied": {
   "en": "The money was taken out of this token's pools: there is nothing to swap with.",
   "ru": "Из пулов этого токена забрали деньги: менять его не на что."
  },
  "no_route": {
   "en": "No pool takes such a swap now. Another amount may go through.",
   "ru": "Сейчас ни один пул не возьмёт такой обмен. Другая сумма может пройти."
  },
  "no_route:options": {
   "en": "Nothing is left with these settings. More exchanges, or a route through another token, may help.",
   "ru": "С такими настройками путей не осталось. Помогут другие биржи или путь через ещё один токен."
  },
  "no_route:two-steps": {
   "en": "This token takes two swaps in a row, which is not done here.",
   "ru": "Этот токен меняется только двумя обменами подряд, здесь так не делают."
  },
  "unsupported_token": {
   "en": "This token cannot be swapped here.",
   "ru": "Этот токен здесь не обменять."
  },
  "unsupported_token:frozen": {
   "en": "This token's contract is frozen in the network: nobody can move it now.",
   "ru": "Контракт этого токена заморожен в сети: сейчас его никому не сдвинуть."
  },
  "unsupported_token:tokenized-stock": {
   "en": "Tokenized stocks are not swapped here.",
   "ru": "Токенизированные акции здесь не меняются."
  },
  "unsupported_token:priced-in-a-coin": {
   "en": "This token trades against another one, not against GRAM.",
   "ru": "Этот токен торгуется к другому, а не к GRAM."
  },
  "unsupported_token:new-launch": {
   "en": "This token has only just been launched. A little later it can be swapped.",
   "ru": "Токен только что запустился. Чуть позже его можно будет обменять."
  },
  "unsupported_pair": {
   "en": "One side of the swap has to be GRAM.",
   "ru": "Одной из сторон обмена должен быть GRAM."
  },
  "taxed_token": {
   "en": "This token takes a cut that no swap would get through.",
   "ru": "У этого токена такой налог, что обмен не пройдёт."
  },
  "taxed_token:refuses-sale": {
   "en": "This token does not let anybody sell it.",
   "ru": "Этот токен не даёт себя продать."
  },
  "taxed_token:refuses-buy": {
   "en": "This token does not let anybody buy it now.",
   "ru": "Этот токен сейчас не даёт себя купить."
  },
  "taxed_token:unmeasured": {
   "en": "The tax of this token is not known exactly, so it cannot be swapped now.",
   "ru": "Точный налог этого токена неизвестен, поэтому сейчас его не обменять."
  },
  "amount_too_small": {
   "en": [
    "The smallest swap here is {min}.",
    "The amount is too small."
   ],
   "ru": [
    "Самый маленький обмен здесь {min}.",
    "Слишком маленькая сумма."
   ]
  },
  "amount_too_large": {
   "en": [
    "No more than {max} goes through at once.",
    "The amount is too large for these pools."
   ],
   "ru": [
    "За один раз пройдёт не больше {max}.",
    "Для этих пулов сумма слишком большая."
   ]
  },
  "amount_too_large:vault": {
   "en": [
    "No more than {max} goes through now: the exchange has no more of this token to give.",
    "The exchange has none of this token left to give. It can still be sold."
   ],
   "ru": [
    "Сейчас пройдёт не больше {max}: больше этого токена биржа не выдаст.",
    "На бирже этого токена не осталось, купить его нельзя. Продать можно."
   ]
  },
  "amount_too_large:sold": {
   "en": "That is more than this launchpad has sold so far.",
   "ru": "На лаунчпаде столько этого токена ещё не продано."
  },
  "amount_too_large:wallet": {
   "en": "This wallet has already bought all that one wallet may buy on this launchpad.",
   "ru": "Этот кошелёк уже купил всё, что одному кошельку можно купить на этом лаунчпаде."
  },
  "insufficient_funds": {
   "en": [
    "It takes {need} with the network's cost, the wallet has {have}.",
    "The wallet does not hold enough for the swap and the network's cost."
   ],
   "ru": [
    "Нужно {need} вместе с расходами сети, в кошельке {have}.",
    "В кошельке не хватает на обмен и расходы сети."
   ]
  },
  "wallet_locked": {
   "en": "These tokens are still locked in the wallet by Blum. They have to be unlocked once first.",
   "ru": "Эти токены Blum ещё держит в кошельке запертыми. Сначала их нужно один раз разблокировать."
  },
  "wallet_message_limit": {
   "en": "This wallet cannot sign so many messages at once.",
   "ru": "Этот кошелёк не подписывает столько сообщений сразу."
  },
  "risk_not_accepted": {
   "en": "The risk has to be accepted first.",
   "ru": "Сначала нужно согласиться с риском."
  },
  "quote_expired": {
   "en": "The price is out of date. A new one is needed.",
   "ru": "Цена устарела. Нужна новая."
  },
  "quote_moved": {
   "en": "The price has changed. A new one is needed.",
   "ru": "Цена изменилась. Нужна новая."
  },
  "invalid_quote": {
   "en": "The price is out of date. A new one is needed.",
   "ru": "Цена устарела. Нужна новая."
  },
  "price_moved": {
   "en": [
    "The price has changed: now at least {least}.",
    "The price has changed. A new one is needed."
   ],
   "ru": [
    "Цена изменилась: теперь не меньше {least}.",
    "Цена изменилась. Нужна новая."
   ]
  },
  "high_impact": {
   "en": [
    "This swap would move the price by {impact}. A smaller amount gets a better rate.",
    "This swap would move the price too far. A smaller amount gets a better rate."
   ],
   "ru": [
    "Этот обмен сдвинет цену на {impact}. На меньшую сумму курс будет лучше.",
    "Этот обмен слишком сильно сдвинет цену. На меньшую сумму курс будет лучше."
   ]
  },
  "rate_limited": {
   "en": "Too many requests. Try again in a few seconds.",
   "ru": "Слишком много запросов. Через несколько секунд можно попробовать ещё раз."
  },
  "unavailable": {
   "en": "The price cannot be read right now. Try again in a few seconds.",
   "ru": "Цена сейчас не читается. Через несколько секунд можно попробовать ещё раз."
  },
  "unavailable:graduated": {
   "en": "The token has just left its launchpad, its pool is opening. Try again in a few seconds.",
   "ru": "Токен только что вышел с лаунчпада, его пул открывается. Через несколько секунд можно попробовать ещё раз."
  },
  "network_error": {
   "en": "There is no connection to the service. Try again in a few seconds.",
   "ru": "Нет связи с сервисом. Через несколько секунд можно попробовать ещё раз."
  },
  "not_buildable": {
   "en": "Only the rate of this token is known here, it cannot be swapped yet.",
   "ru": "Для этого токена здесь известен только курс, обменять его пока нельзя."
  },
  "declined": {
   "en": "Cancelled. Nothing was sent.",
   "ru": "Отменено. Ничего не отправлено."
  },
  "rejected": {
   "en": "Cancelled in the wallet. Nothing was sent.",
   "ru": "Отменено в кошельке. Ничего не отправлено."
  },
  "unverified": {
   "en": "The transaction could not be proven, so it was not signed. Nothing was sent.",
   "ru": "Проверить транзакцию не удалось, поэтому её не подписали. Ничего не отправлено."
  },
  "send_failed": {
   "en": "No server of the network has confirmed that it took the message. It may still go through.",
   "ru": "Ни один сервер сети не подтвердил, что принял сообщение. Оно ещё может пройти."
  },
  "closed": {
   "en": "This live price has been switched off.",
   "ru": "Эта живая цена уже выключена."
  },
  "?:none": {
   "en": "It did not work. Nothing was sent.",
   "ru": "Не получилось. Ничего не отправлено."
  }
 },
 "ends": {
  "pending": {
   "en": "The swap is not finished yet.",
   "ru": "Обмен ещё не закончен."
  },
  "pending:sent": {
   "en": "On its way.",
   "ru": "Обмен идёт."
  },
  "success": {
   "en": [
    "Done: {got}.",
    "Done."
   ],
   "ru": [
    "Готово: {got}.",
    "Готово."
   ]
  },
  "partial": {
   "en": [
    "Part of the swap went through: {got} came, {back} went back to the wallet.",
    "Part of the swap went through, the rest went back to the wallet."
   ],
   "ru": [
    "Прошла часть обмена: пришло {got}, вернулось {back}.",
    "Прошла часть обмена, остальное вернулось в кошелёк."
   ]
  },
  "stopped": {
   "en": [
    "The price ran away on the second step: {got} came instead.",
    "The price ran away on the second step, the token in the middle came instead."
   ],
   "ru": [
    "Цена ушла на втором шаге: вместо этого пришло {got}.",
    "Цена ушла на втором шаге, пришёл промежуточный токен."
   ]
  },
  "refunded": {
   "en": [
    "The price went past the limit, so {back} went back to the wallet. The network's cost and the fee are spent.",
    "The price went past the limit, so the money went back to the wallet. The network's cost and the fee are spent."
   ],
   "ru": [
    "Цена ушла дальше лимита, и {back} вернулось в кошелёк. Потрачены расходы сети и комиссия.",
    "Цена ушла дальше лимита, и деньги вернулись в кошелёк. Потрачены расходы сети и комиссия."
   ]
  },
  "refunded:graduated": {
   "en": "The launch was over before the swap arrived, so the money went back to the wallet. The token trades on an exchange now. The network's cost and the fee are spent.",
   "ru": "Сбор закончился раньше, чем дошёл обмен, и деньги вернулись в кошелёк. Токен уже торгуется на бирже. Потрачены расходы сети и комиссия."
  },
  "failed": {
   "en": "The wallet did not send the swap. Most often there is too little GRAM in it.",
   "ru": "Кошелёк не отправил обмен. Чаще всего в нём не хватает GRAM."
  },
  "expired": {
   "en": "Not signed in time, nothing was sent.",
   "ru": "Не подписано вовремя, ничего не отправлено."
  },
  "expired:error": {
   "en": "The wallet did not confirm the swap, and nothing was sent.",
   "ru": "Кошелёк не подтвердил обмен, ничего не отправлено."
  },
  "expired:send_failed": {
   "en": "The network did not take the message, and the swap's time is over. Nothing was spent.",
   "ru": "Сеть не приняла сообщение, а время обмена вышло. Ничего не потрачено."
  },
  "unknown": {
   "en": "The end could not be read. Look in the wallet before trying again.",
   "ru": "Итог прочитать не удалось. Прежде чем пробовать снова, нужно посмотреть в кошелёк."
  },
  "unknown:none": {
   "en": "Nothing has gone out so far, but it still may. Look in the wallet before trying again.",
   "ru": "Пока ничего не ушло, но ещё может уйти. Прежде чем пробовать снова, нужно посмотреть в кошелёк."
  },
  "unknown:sent": {
   "en": "Sent, but the end could not be read. Look in the wallet.",
   "ru": "Отправлено, но итог прочитать не удалось. Его видно в кошельке."
  },
  "note:net": {
   "en": "The fees are taken off, the network's cost is not.",
   "ru": "Комиссии уже вычтены, расходы сети нет."
  },
  "note:gross": {
   "en": "Neither the fees nor the network's cost is taken off.",
   "ru": "Комиссии и расходы сети ещё не вычтены."
  }
 }
};
